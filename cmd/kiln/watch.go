package main

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Compare the entire input set. A single newest timestamp misses removals,
// renames and edits to files restored from source control.
func stamp() string {
	h := sha256.New()
	for _, root := range []string{"app", "ent/schema", "go.mod", "go.sum"} {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			if info, e := d.Info(); e == nil {
				fmt.Fprintf(h, "%q %d %d\n", path, info.ModTime().UnixNano(), info.Size())
			}
			return nil
		})
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

type devProcess struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func launch(args ...string) *devProcess {
	c := command(args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	must(c.Start())
	p := &devProcess{c, make(chan struct{})}
	go func() { c.Wait(); close(p.done) }()
	return p
}

func (p *devProcess) stop() {
	if p == nil {
		return
	}
	select {
	case <-p.done:
		return
	default:
	}
	_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(12 * time.Second):
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		<-p.done
	}
}

// The watcher coordinates with the web supervisor through ignored marker
// files. Never advertise a new contract until the replacement API is ready.
func dev() {
	if !exists("web/node_modules") {
		setup()
	} else {
		infra()
		syncApp()
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	const building = "web/.kiln/go-building"
	const failed = "web/.kiln/go-error"
	os.Remove(building)
	os.Remove(failed)
	defer os.Remove(building)
	const bin = ".kiln/server"
	exe, err := os.Executable()
	must(err)
	run("go", "build", "-o", bin, "./cmd/server")
	api := launch(bin)
	defer func() { api.stop() }()
	if !waitForAPI(stop) {
		return
	}
	worker := launch(bin, "worker")
	defer func() { worker.stop() }()
	web := launch("npm", "--prefix", "web", "run", "dev")
	defer web.stop()
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	previous := stamp()
	for {
		select {
		case <-stop:
			return
		case <-api.done:
			panic("API stopped. Check the server log above")
		case <-worker.done:
			panic("worker stopped. Check the worker log above")
		case <-web.done:
			panic("web server stopped. Check the web log above")
		case <-ticker.C:
			now := stamp()
			if now == previous {
				continue
			}
			previous = now
			step("rebuild", "Go API and worker")
			write(building, now)
			if command(exe, "sync").Run() != nil || command("go", "build", "-o", bin, "./cmd/server").Run() != nil {
				write(failed, now)
				os.Remove(building)
				step("failed", "keeping the last working Go build")
				continue
			}
			worker.stop()
			api.stop()
			api = launch(bin)
			if !waitForAPI(stop) {
				return
			}
			worker = launch(bin, "worker")
			os.Remove(failed)
			os.Remove(building)
			write("web/.kiln/go-ready", time.Now().UTC().Format(time.RFC3339Nano))
			step("ready", "Go API and worker")
		}
	}
}
