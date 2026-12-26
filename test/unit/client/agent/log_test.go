package agent_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bytedance/sonic"
	"github.com/hcd233/aris-mass/internal/client/agent"
)

const (
	logStart   = `{"time":"2026-12-25T01:02:03Z","level":"info","event":"started"}` + "\n"
	logWarn    = `{"time":"2026-12-25T01:02:02Z","level":"warn","event":"disconnected","reason":"network"}` + "\n"
	logFailure = `{"time":"2026-12-25T01:02:01Z","level":"error","event":"task_failed","reason":"busy","tool":"pi"}` + "\n"
	logReady   = `{"time":"2026-12-25T01:02:00Z","level":"info","event":"tool_ready","tool":"codex","sessions":4,"skipped":2}` + "\n"
)

func logPath(t *testing.T) (root, path string) {
	t.Helper()
	root = t.TempDir()
	dir := filepath.Join(root, "agent")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return root, filepath.Join(dir, "agent.log")
}

func writeLog(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func appendLog(t *testing.T, path, text string) {
	t.Helper()
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	f, err := dir.OpenFile(filepath.Base(path), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func readLog(t *testing.T, root string, opts agent.LogOptions) (entries []agent.LogEntry, invalid int) {
	t.Helper()
	entries = []agent.LogEntry{}
	err := agent.ReadLogs(
		t.Context(),
		root,
		opts,
		func(entry agent.LogEntry) error { entries = append(entries, entry); return nil },
		func() { invalid++ },
	)
	if err != nil {
		t.Fatal(err)
	}
	return entries, invalid
}

const traceForLogs = "11111111-1111-4111-8111-111111111111"

var tracedWarning = strings.Replace(logWarn, `}`, `,"traceID":"`+traceForLogs+`"}`, 1)

func TestAgentTraceReplay(t *testing.T) {
	t.Parallel()
	root, path := logPath(t)
	bad := strings.Replace(tracedWarning, traceForLogs, "private-trace", 1)
	success := strings.Replace(logStart, `}`, `,"traceID":"`+traceForLogs+`"}`, 1)
	local := strings.Replace(tracedWarning, "network", "local", 1)
	native := strings.Replace(logFailure, `}`, `,"traceID":"`+traceForLogs+`"}`, 1)
	writeLog(t, path+".1", logStart+tracedWarning)
	writeLog(t, path, bad+success+local+native+logFailure)
	got, invalid := readLog(t, root, agent.LogOptions{Tail: 10})
	if len(got) != 3 || invalid != 4 {
		t.Fatalf("decoded %d valid, %d invalid events", len(got), invalid)
	}
	render := agent.Renderer{Width: 24}
	for i, entry := range got {
		out := render.Log(entry)
		if strings.Contains(out, traceForLogs) != (i == 1) || strings.Contains(out, "private-") {
			t.Fatal("unexpected trace while replaying rotated logs")
		}
	}
}

func TestReadLogs(t *testing.T) {
	t.Parallel()
	root, path := logPath(t)
	writeLog(t, path+".1", logFailure+logWarn+logStart)
	writeLog(t, path, logFailure+logReady+logStart)
	for _, tc := range []struct {
		level string
		tail  int
		want  []string
	}{
		{"", 0, nil},
		{"warn", 2, []string{"disconnected", "task_failed"}},
		{"error", 1, []string{"task_failed"}},
		{"info", 3, []string{"task_failed", "tool_ready", "started"}},
		{"", 10000, []string{"task_failed", "disconnected", "started", "task_failed", "tool_ready", "started"}},
	} {
		entries, invalid := readLog(t, root, agent.LogOptions{Tail: tc.tail, Level: tc.level})
		got := []string{}
		for _, e := range entries {
			got = append(got, e.Event)
		}
		if invalid != 0 || !slices.Equal(got, tc.want) {
			t.Fatalf("level=%s tail=%d: %v，跳过 %d 行", tc.level, tc.tail, got, invalid)
		}
	}
}

func TestReadLogsMissingAndOptions(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), ".aris")
	for _, path := range []string{root, filepath.Join(root, "agent"), filepath.Join(root, "agent", "agent.log")} {
		entries, invalid := readLog(t, root, agent.LogOptions{Tail: 50})
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) || len(entries) != 0 || invalid != 0 {
			t.Fatalf("被动读取不能创建 %s 或报告无效记录：%v", path, err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, opts := range []agent.LogOptions{{Tail: -1}, {Tail: 10001}, {Level: "debug"}, {Level: "WARN"}} {
		err := agent.ReadLogs(
			t.Context(),
			root,
			opts,
			func(agent.LogEntry) error { return nil },
			nil,
		)
		if !errors.Is(err, agent.ErrLogOptions) {
			t.Fatalf("应先拒绝非法选项 %+v: %v", opts, err)
		}
	}
}

func TestReadLogsRejectsUntrustedFields(t *testing.T) {
	t.Parallel()
	root, path := logPath(t)
	bad := []string{
		"not-json SECRET\n", "{}\n", "\n", strings.Repeat("SECRET", 1<<16) + logWarn,
		strings.Replace(logStart, "started", "SECRET", 1),
		strings.Replace(logStart, "info", "SECRET", 1),
		strings.Replace(logFailure, "busy", "SECRET", 1),
		strings.Replace(logFailure, "pi", "SECRET", 1),
		strings.Replace(logReady, `:4`, `:-1`, 1),
		strings.Replace(logReady, `:4`, `:999999999999999999`, 1),
		strings.Replace(logReady, `:4`, `:null`, 1),
		strings.Replace(logWarn, "2026-12-25", "SECRET", 1),
		strings.Replace(logWarn, "02Z", "02+08:00", 1),
		strings.Replace(logWarn, "02Z", "02SECRET", 1),
		strings.Replace(logStart, "}", `,"message":"SECRET"}`, 1),
		strings.Replace(logStart, "}", `,"sessions":100}`, 1),
		strings.Replace(logStart, "{", `{"event":"SECRET",`, 1),
		strings.Replace(logStart, "event", "EVENT", 1),
		strings.Replace(logStart, "}", "} SECRET", 1),
	}
	writeLog(t, path, strings.Join(bad, "")+logReady+logFailure+strings.TrimSuffix(logWarn, "\n"))
	entries, invalid := readLog(t, root, agent.LogOptions{Tail: 100})
	if len(entries) != 2 || invalid != len(bad) {
		t.Fatalf("有效 %d、损坏 %d，期望 2 和 %d，末尾半行应等待", len(entries), invalid, len(bad))
	}
	if entries[0].Sessions != 4 || entries[0].Skipped != 2 || entries[1].Reason != "busy" || entries[1].Tool != "pi" {
		t.Fatal("白名单字段丢失")
	}
	encoded, err := sonic.MarshalString(entries)
	if err != nil || strings.Contains(encoded, "SECRET") {
		t.Fatal("导出不应带出非法原文")
	}
}

func TestReadLogsCallbackAndCancellation(t *testing.T) {
	t.Parallel()
	root, path := logPath(t)
	writeLog(t, path, logStart+logWarn)
	for _, want := range []error{io.ErrClosedPipe, context.Canceled} {
		ctx, cancel := context.WithCancel(t.Context())
		var calls int
		err := agent.ReadLogs(
			ctx,
			root,
			agent.LogOptions{Tail: 2, Follow: true},
			func(agent.LogEntry) error {
				calls++
				cancel()
				if errors.Is(want, context.Canceled) {
					return nil
				}
				return want
			},
			nil,
		)
		cancel()
		if !errors.Is(err, want) || calls != 1 {
			t.Fatalf("回放未按要求终止：%v，发出 %d 条", err, calls)
		}
	}
}

func TestFollowLogs(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		root, path := logPath(t)
		writeLog(t, path+".1", logFailure)
		writeLog(t, path, logWarn+strings.TrimSuffix(logFailure, "\n"))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		got := []string{}
		var invalid int
		done := make(chan error, 1)
		go func() {
			done <- agent.ReadLogs(
				ctx,
				root,
				agent.LogOptions{Tail: 1, Level: "warn", Follow: true},
				func(e agent.LogEntry) error { got = append(got, e.Event); return nil },
				func() { invalid++ },
			)
		}()
		check := func(want ...string) {
			t.Helper()
			<-time.After(time.Second)
			synctest.Wait()
			if !slices.Equal(got, want) {
				t.Fatalf("跟随得到 %v，期望 %v", got, want)
			}
			got = got[:0]
		}
		check("disconnected")
		appendLog(t, path, "\n"+logStart+strings.Repeat("SECRET", 1<<15))
		check("task_failed")
		appendLog(t, path, logFailure+tracedWarning)
		if err := os.Rename(path, path+".1"); err != nil {
			t.Fatal(err)
		}
		writeLog(t, path, logFailure)
		check("disconnected", "task_failed")
		if invalid != 1 {
			t.Fatalf("超长行只应告警一次，实际 %d", invalid)
		}
		writeLog(t, path, logWarn+logWarn)
		check("disconnected", "disconnected")
		writeLog(t, path, strings.Replace(logWarn, "01:02:02", "03:04:05", 1)+logWarn)
		check("disconnected", "disconnected")
		writeLog(t, path, logFailure)
		check("task_failed")
		writeLog(t, path, strings.Replace(logFailure, "busy", "auth", 1))
		check()
		if invalid != 2 {
			t.Fatal("等长截断及非法任务原因未识别")
		}
		appendLog(t, path, strings.TrimSuffix(logWarn, "\n"))
		check()
		if err := os.Rename(path, path+".1"); err != nil {
			t.Fatal(err)
		}
		check()
		appendLog(t, path+".1", "\n")
		writeLog(t, path, logFailure)
		check("disconnected", "task_failed")
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}

func TestFollowLogsReusedFileIdentity(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		root, path := logPath(t)
		writeLog(t, path+".1", logFailure)
		writeLog(t, path, logStart)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		got := []string{}
		err := agent.ReadLogs(
			ctx,
			root,
			agent.LogOptions{Tail: 1, Follow: true},
			func(e agent.LogEntry) error {
				got = append(got, e.Event)
				// 用改名固定相同的文件身份和前缀，不依赖文件系统恰好复用 inode。
				switch len(got) {
				case 1:
					appendLog(t, path, logWarn)
					if err := os.Rename(path, path+".old"); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(path+".1", path); err != nil {
						t.Fatal(err)
					}
				case 3:
					if err := os.Rename(path+".old", path); err != nil {
						t.Fatal(err)
					}
				}
				return nil
			},
			nil,
		)
		want := []string{"started", "disconnected", "task_failed", "started", "disconnected"}
		if !errors.Is(err, context.DeadlineExceeded) || !slices.Equal(got, want) {
			t.Fatalf("新日志继承了旧备份或已补读文件的游标：%v，期望 %v，错误 %v", got, want, err)
		}
	})
}

func TestFollowLogsRewrittenPrefix(t *testing.T) {
	t.Parallel()
	for _, tail := range []int{0, 1} {
		synctest.Test(t, func(t *testing.T) {
			root, path := logPath(t)
			before := strings.Repeat(logStart, 65)
			writeLog(t, path, before)
			if err := os.Chtimes(path, time.Now(), time.Now()); err != nil {
				t.Fatal(err)
			}
			original, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			got := []int{}
			done := make(chan error, 1)
			go func() {
				done <- agent.ReadLogs(
					ctx,
					root,
					agent.LogOptions{Tail: tail, Follow: true},
					func(e agent.LogEntry) error { got = append(got, e.Time.Second()); return nil },
					nil,
				)
			}()
			<-time.After(time.Second)
			synctest.Wait()
			if len(got) != tail {
				t.Fatalf("回放数量 %d，预期 %d", len(got), tail)
			}
			// 先只改首条，保证末尾 4 KiB 相同；再仅改最后一条。两次都恢复原 mtime。
			first := strings.Replace(before, "02:03Z", "02:04Z", 1)
			last := strings.TrimSuffix(first, logStart) + strings.Replace(logStart, "02:03Z", "02:05Z", 1)
			for i, text := range []string{first, last} {
				got = got[:0]
				writeLog(t, path, text)
				if err := os.Chtimes(path, original.ModTime(), original.ModTime()); err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(path)
				if err != nil || !os.SameFile(original, info) || info.Size() != original.Size() || !info.ModTime().Equal(original.ModTime()) {
					t.Fatal("回归夹具未保留同一文件、长度和 mtime")
				}
				<-time.After(time.Second)
				synctest.Wait()
				if len(got) != 65 || got[0] != 4 || got[64] != []int{3, 5}[i] {
					t.Fatalf("tail %d：第 %d 次改写后仅收到 %v", tail, i+1, got)
				}
			}
			appendLog(t, path, logWarn)
			<-time.After(time.Second)
			synctest.Wait()
			if len(got) != 66 || got[65] != 2 {
				t.Fatal("普通追加不得重放已经读过的前缀")
			}
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}

func TestFollowLogsRotateDuringReplay(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		root, path := logPath(t)
		writeLog(t, path, logStart)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		got := []string{}
		err := agent.ReadLogs(
			ctx,
			root,
			agent.LogOptions{Tail: 1, Follow: true},
			func(e agent.LogEntry) error {
				got = append(got, e.Event)
				if e.Event == "started" {
					appendLog(t, path, logWarn)
					if err := os.Rename(path, path+".old"); err != nil {
						t.Fatal(err)
					}
					writeLog(t, path, logFailure)
				}
				return nil
			},
			nil,
		)
		if !errors.Is(err, context.DeadlineExceeded) || !slices.Equal(got, []string{"started", "disconnected", "task_failed"}) {
			t.Fatalf("回放与跟随交接时丢失或重复：%v, %v", got, err)
		}
	})
}

func TestFollowLogsFromEndAndMissing(t *testing.T) {
	t.Parallel()
	for _, missing := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), ".aris")
			dir := filepath.Join(root, "agent")
			path := filepath.Join(dir, "agent.log")
			if !missing {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				writeLog(t, path, logStart+logWarn)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			got := []string{}
			done := make(chan error, 1)
			go func() {
				done <- agent.ReadLogs(
					ctx,
					root,
					agent.LogOptions{Follow: true},
					func(e agent.LogEntry) error { got = append(got, e.Event); return nil },
					nil,
				)
			}()
			synctest.Wait()
			if missing {
				if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("跟随不应创建目录")
				}
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				writeLog(t, path, logFailure)
			} else {
				appendLog(t, path, logFailure)
			}
			<-time.After(time.Second)
			synctest.Wait()
			if !slices.Equal(got, []string{"task_failed"}) {
				t.Fatalf("tail 0 -f: %v", got)
			}
			if err := os.Symlink(path, path+".1"); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if !errors.Is(err, agent.ErrLogAccess) {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("跟随未复核备份权限")
			}
		})
	}
}
