package agent

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"hash/crc64"
	"io"
	"os"
	"time"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/ast"
	"github.com/hcd233/aris-mass/internal/common/enum"
	"golang.org/x/sys/unix"
)

type LogOptions struct {
	Tail   int
	Level  string
	Follow bool
}

var logJSON = sonic.Config{
	CaseSensitive: true, DisallowUnknownFields: true, ValidateString: true, CopyString: true,
}.Froze()

func decodeLogLine(line []byte) (LogEntry, bool) {
	var entry LogEntry
	if err := logJSON.Unmarshal(line, &entry); err != nil || !entry.valid() {
		return LogEntry{}, false
	}
	// 结构体解码会把 null 当零值，并保留重复键的最后一个值。
	node, err := sonic.Get(line)
	if err != nil {
		return LogEntry{}, false
	}
	fields, err := node.Properties()
	if err != nil {
		return LogEntry{}, false
	}
	seen := map[string]bool{}
	var field ast.Pair
	for fields.Next(&field) {
		if seen[field.Key] || field.Value.TypeSafe() == ast.V_NULL {
			return LogEntry{}, false
		}
		seen[field.Key] = true
	}
	return entry, true
}

// ReadLogs 按写入顺序回放最低级别匹配的末尾 Tail 条。空 Level 表示 info。
// 跟随期间的取消返回 ctx.Err()；损坏行只通知 onInvalid，不回传原文或解码错误。
func ReadLogs(
	ctx context.Context,
	root string,
	opts LogOptions,
	emit func(LogEntry) error,
	onInvalid func(),
) error {
	level := logLevel(cmp.Or(opts.Level, enum.AgentLogInfo))
	if opts.Tail < logMinTail || opts.Tail > logMaxTail || level == logLevelInvalid || emit == nil {
		return ErrLogOptions
	}
	r := logReader{level: level, onInvalid: onInvalid, follow: opts.Follow}
	defer func() {
		r.current.close()
		r.backup.close()
	}()
	tail := make([]LogEntry, opts.Tail)
	var count int
	if opts.Tail > logMinTail {
		r.emit = func(entry LogEntry) error {
			tail[count%len(tail)] = entry
			count++
			return nil
		}
	}
	if err := r.read(ctx, root); err != nil {
		return err
	}
	for i := max(logMinTail, count-len(tail)); i < count; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := emit(tail[i%len(tail)]); err != nil {
			return err
		}
	}
	if !opts.Follow {
		return ctx.Err()
	}
	r.emit = emit
	tick := time.Tick(logPollInterval)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick:
			if err := r.read(ctx, root); err != nil {
				return err
			}
		}
	}
}

type logReader struct {
	level     int
	follow    bool
	emit      func(LogEntry) error
	onInvalid func()
	cursors   []logCursor
	current   logNode
	backup    logNode
}

func (n logNode) same(other logNode) bool {
	return n.info != nil && other.info != nil && os.SameFile(n.info, other.info)
}

// 回放或等待期间，旧文件可能追加后被移出两个固定路径。只在仍是私有文件时补读一次。
func (n logNode) moved(current, backup logNode) logNode {
	if n.file == nil || n.same(current) || n.same(backup) {
		return logNode{}
	}
	info, err := n.file.Stat()
	if err != nil || !ownerMatches(info) || !logModeOK(logFileName, info) {
		return logNode{}
	}
	n.info = info
	return n
}

func (r *logReader) read(ctx context.Context, root string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := openLogDir(root)
	if err != nil || dir.file == nil {
		return err
	}
	defer dir.close()
	fd := int(dir.file.Fd())
	// 先固定当前文件，再打开备份。两次打开之间轮转时同一个 inode 只能处理一次。
	current, err := openLogNode(fd, logFileName, os.O_RDONLY)
	if err != nil {
		return err
	}
	backup, err := openLogNode(fd, logBackupName, os.O_RDONLY)
	if err != nil {
		current.close()
		return err
	}
	if current.same(backup) {
		current.close()
		current = logNode{}
	}
	// 保持两个游标对应的文件打开，避免轮转后 inode 被复用。
	previous := r.current
	defer previous.close()
	defer r.backup.close()
	r.current, r.backup = current, backup
	moved := previous.moved(current, backup)
	next := []logCursor{}
	for _, node := range []logNode{moved, backup, current} {
		if node.file == nil {
			continue
		}
		cursor, err := r.cursor(ctx, node)
		if err != nil {
			return err
		}
		if err := cursor.scan(ctx, node, r); err != nil {
			return err
		}
		if node.file != moved.file {
			next = append(next, cursor)
		}
	}
	r.cursors = next
	return nil
}

func (r *logReader) consume(line []byte, overlong bool) error {
	if r.emit == nil {
		return nil
	}
	if !overlong {
		if entry, ok := decodeLogLine(line); ok {
			if logLevel(entry.Level) < r.level {
				return nil
			}
			return r.emit(entry)
		}
	}
	if r.onInvalid != nil {
		r.onInvalid()
	}
	return nil
}

var logChecksumTable = crc64.MakeTable(crc64.ECMA)

type logCursor struct {
	info       os.FileInfo
	ctime      unix.Timespec
	offset     int64
	checksum   uint64
	isOverlong bool
}

func (r *logReader) cursor(ctx context.Context, n logNode) (logCursor, error) {
	if !r.follow && r.emit == nil {
		return logCursor{info: n.info, offset: n.info.Size()}, nil
	}
	var ctime unix.Timespec
	if r.follow {
		var stat unix.Stat_t
		// mtime 可被恢复；未取得 ctime 或仍处于最近一次写入的时间粒度内时，不走快路径。
		if unix.Fstat(int(n.file.Fd()), &stat) == nil && time.Since(time.Unix(stat.Ctim.Unix())) >= logPollInterval {
			ctime = stat.Ctim
		}
	}
	for _, old := range r.cursors {
		if !os.SameFile(old.info, n.info) || old.offset > n.info.Size() {
			continue
		}
		// 轮转只允许当前文件变成备份，新当前文件不能继承旧备份的偏移。
		if old.info.Name() == logBackupName && n.info.Name() == logFileName {
			continue
		}
		same, err := old.samePrefix(ctx, n, ctime)
		if err != nil {
			return logCursor{}, err
		}
		if same {
			old.info = n.info
			old.ctime = ctime
			return old, nil
		}
	}
	return logCursor{info: n.info, ctime: ctime}, nil
}

// 同 inode 截断再写可能保留原长和尾部。仅在元数据变化时分块核对已消费的全部前缀。
func (c logCursor) samePrefix(ctx context.Context, n logNode, ctime unix.Timespec) (bool, error) {
	stable := ctime != (unix.Timespec{}) && ctime == c.ctime
	if stable && n.info.Size() == c.info.Size() && n.info.ModTime().Equal(c.info.ModTime()) {
		return true, nil
	}
	var buf [logVerifyBlock]byte
	var sum uint64
	var offset int64
	for offset < c.offset {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		part := buf[:min(logVerifyBlock, c.offset-offset)]
		_, err := n.file.ReadAt(part, offset)
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, ErrLogAccess
		}
		sum = crc64.Update(sum, logChecksumTable, part)
		offset += int64(len(part))
	}
	return sum == c.checksum, nil
}

func (c *logCursor) scan(ctx context.Context, n logNode, r *logReader) error {
	if n.info.Size() == c.offset {
		return nil
	}
	// 固定本轮快照边界，避免持续追加导致回放不结束。EOF 半行不提交偏移。
	section := io.NewSectionReader(n.file, c.offset, n.info.Size()-c.offset)
	reader := bufio.NewReaderSize(section, logMaxLine)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, err := reader.ReadSlice(logNewline)
		switch {
		case errors.Is(err, io.EOF):
			return nil
		case errors.Is(err, bufio.ErrBufferFull):
			c.isOverlong = true
		case err != nil:
			return ErrLogAccess
		default:
			if err := r.consume(line, c.isOverlong); err != nil {
				return err
			}
			c.isOverlong = false
		}
		c.offset += int64(len(line))
		if r.follow {
			c.checksum = crc64.Update(c.checksum, logChecksumTable, line)
		}
	}
}
