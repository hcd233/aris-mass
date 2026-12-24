package native

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"unicode/utf8"
)

// ReadLines 以完整 UTF-8 行交付独占子进程的输出，超长或损坏时终止读取。
func ReadLines(ctx context.Context, stdout io.Reader, frames chan<- []byte) {
	defer close(frames)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(nil, maxLine)
	for scanner.Scan() {
		if !utf8.Valid(scanner.Bytes()) {
			return
		}
		select {
		case frames <- bytes.Clone(scanner.Bytes()):
		case <-ctx.Done():
			return
		}
	}
}

// WriteLine 超时或取消时终止自有进程组，释放被写满的管道。
func WriteLine(ctx context.Context, stdin io.Writer, raw []byte, stop func()) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	writer, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	detach := context.AfterFunc(writer, stop)
	defer detach()
	_, err := stdin.Write(append(raw, '\n'))
	if writer.Err() != nil {
		return writer.Err()
	}
	if err != nil {
		return ErrNative
	}
	return nil
}
