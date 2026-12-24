package agentconnection_test

import (
	"context"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func agentRedis(t *testing.T) *redis.Client {
	t.Helper()
	_, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("install redis-server to run isolated Agent tests")
	}
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	// t.Context 在清理前就会取消。等守护进程下线、API 处理完在途轮询后，再由下方清理函数收回 Redis。
	cmd := exec.CommandContext(
		context.WithoutCancel(t.Context()),
		"redis-server", "-", "--bind", "127.0.0.1", "--save", "", "--appendonly", "no",
	)
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader("port " + port + "\n")
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(&redis.Options{Addr: addr, MaxRetries: -1})
	t.Cleanup(func() {
		_ = client.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("isolated Redis unavailable", ctx.Err())
		case <-ticker.C:
			info, err := client.Info(ctx, "server").Result()
			if err == nil {
				if !strings.Contains(info, "process_id:"+strconv.Itoa(cmd.Process.Pid)+"\r\n") {
					t.Fatal("unexpected redis on test port")
				}
				return client
			}
		}
	}
}
