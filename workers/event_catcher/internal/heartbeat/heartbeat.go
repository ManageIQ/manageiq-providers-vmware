// Package heartbeat signals liveness via sd_notify or WORKER_HEARTBEAT_FILE; no-op with neither.
package heartbeat

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type Beater struct {
	mode          mode
	socketPath    string
	heartbeatFile string
	timeout       int
}

type mode int

const (
	modeNoop mode = iota
	modeSDNotify
	modeFile
)

func New(timeout int) *Beater {
	if sock := os.Getenv("NOTIFY_SOCKET"); sock != "" {
		return &Beater{mode: modeSDNotify, socketPath: sock, timeout: timeout}
	}
	if file := os.Getenv("WORKER_HEARTBEAT_FILE"); file != "" {
		return &Beater{mode: modeFile, heartbeatFile: file, timeout: timeout}
	}
	return &Beater{mode: modeNoop}
}

func (b *Beater) Ready() error {
	if b.mode == modeSDNotify {
		return b.notify("READY=1")
	}
	return nil
}

func (b *Beater) Beat() error {
	switch b.mode {
	case modeSDNotify:
		return b.notify("WATCHDOG=1")
	case modeFile:
		deadline := time.Now().Unix() + int64(b.timeout)
		return os.WriteFile(b.heartbeatFile, []byte(strconv.FormatInt(deadline, 10)+"\n"), 0o644)
	}
	return nil
}

func (b *Beater) Stopping() error {
	if b.mode == modeSDNotify {
		return b.notify("STOPPING=1")
	}
	return nil
}

// A leading '@' marks an abstract socket, which Go addresses with a leading null byte.
func (b *Beater) notify(payload string) error {
	addr := b.socketPath
	if strings.HasPrefix(addr, "@") {
		addr = "\x00" + addr[1:]
	}

	conn, err := net.Dial("unixgram", addr)
	if err != nil {
		return fmt.Errorf("sd_notify dial %s: %w", b.socketPath, err)
	}
	defer conn.Close()

	_, err = conn.Write([]byte(payload))
	return err
}
