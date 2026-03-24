package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"io/ioutil"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ResolveSupervisor manages the DaVinci Resolve process and ensures a single
// instance is running.
type ResolveSupervisor struct {
	pidPath string
	cmd     *exec.Cmd
}

// isRunning checks whether the spawned process or PID file indicates an active
// Resolve instance.
func (s *ResolveSupervisor) isRunning() bool {
	if s.cmd != nil && s.cmd.Process != nil {
		if err := s.cmd.Process.Signal(syscall.Signal(0)); err == nil {
			return true
		}
	}
	if s.pidPath != "" {
		if data, err := ioutil.ReadFile(s.pidPath); err == nil {
			pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
			if err == nil && pid > 0 {
				process, err := os.FindProcess(pid)
				if err == nil {
					if err := process.Signal(syscall.Signal(0)); err == nil {
						log.Printf("Found existing Resolve process with PID: %d", pid)
						return true
					}
				}
			}
		}
	}
	return false
}

// takeLock writes the current process's PID to a file to enforce single
// supervisor instance.
func (s *ResolveSupervisor) takeLock() error {
	if s.pidPath == "" {
		s.pidPath = filepath.Join(os.TempDir(), "resolve_supervisor.pid")
	}
	pid := os.Getpid()
	return ioutil.WriteFile(s.pidPath, []byte(fmt.Sprintf("%d", pid)), 0644)
}

// releaseLock removes the PID file.
func (s *ResolveSupervisor) releaseLock() error {
	if s.pidPath != "" {
		return os.Remove(s.pidPath)
	}
	return nil
}

// streamAndTag prefixes lines read from a reader and logs them.
func streamAndTag(reader io.Reader, tag string) {
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		log.Printf("[%s] %s", tag, scanner.Text())
	}
}

// EnsureRunning starts Resolve if it isn't already running.
func (s *ResolveSupervisor) EnsureRunning(ctx context.Context) error {
	if s.isRunning() {
		return nil
	}
	if err := s.takeLock(); err != nil {
		return err
	}
	bin := "/Applications/DaVinci Resolve/DaVinci Resolve.app/Contents/MacOS/Resolve"
	s.cmd = exec.CommandContext(ctx, bin, "-nogui")

	stdout, _ := s.cmd.StdoutPipe()
	stderr, _ := s.cmd.StderrPipe()

	if err := s.cmd.Start(); err != nil {
		s.releaseLock()
		return err
	}
	go streamAndTag(stdout, "RESOLVE-STDOUT")
	go streamAndTag(stderr, "RESOLVE-STDERR")
	return nil
}

// Stop gracefully terminates Resolve and releases the lock file.
func (s *ResolveSupervisor) Stop() error {
	if s.cmd != nil && s.cmd.Process != nil {
		if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			log.Printf("Error sending SIGTERM to Resolve: %v", err)
			if err := s.cmd.Process.Kill(); err != nil {
				return fmt.Errorf("failed to kill Resolve process: %w", err)
			}
		}
		if err := s.cmd.Wait(); err != nil {
			log.Printf("Resolve exited with error: %v", err)
		}
		s.cmd = nil
	}
	return s.releaseLock()
}

// waitForResolveInitialization waits until Resolve signals it is ready via
// logs or the API being available.
func waitForResolveInitialization(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	log.Println("Waiting for Resolve to be fully initialized...")
	logFile := filepath.Join(os.TempDir(), "resolve_startup.log")
	cmd := exec.Command("log", "stream", "--predicate", "process == \"Resolve\" OR process CONTAINS \"FusionScript\"")
	file, err := os.Create(logFile)
	if err != nil {
		return fmt.Errorf("failed to create log file: %v", err)
	}
	defer file.Close()
	defer os.Remove(logFile)
	cmd.Stdout = file
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start log streaming: %v", err)
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-done:
			cmd.Process.Kill()
		case <-ctx.Done():
			cmd.Process.Kill()
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			content, err := ioutil.ReadFile(logFile)
			if err == nil {
				logContent := string(content)
				if strings.Contains(logContent, "Accepted new client") &&
					strings.Contains(logContent, "FusionScript Server") &&
					strings.Contains(logContent, "Started") &&
					strings.Contains(logContent, "Host 'Resolve'") &&
					strings.Contains(logContent, "Added") {
					log.Println("Resolve is fully initialized and ready")
					return nil
				}
			}
			apiCmd := exec.Command("python3", "-c", `
import sys
try:
    sys.path.append("/Library/Application Support/Blackmagic Design/DaVinci Resolve/Developer/Scripting/Modules")
    import DaVinciResolveScript as dvr
    resolve = dvr.scriptapp("Resolve")
    if resolve is not None:
        print("Resolve API is available")
        sys.exit(0)
    sys.exit(1)
except Exception as e:
    sys.exit(1)
`)
			if err := apiCmd.Run(); err == nil {
				log.Println("Resolve API is available")
				return nil
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("timeout waiting for Resolve initialization")
			}
		}
	}
}

// runPostProcessScript runs the provided Python script against matches.
func runPostProcessScript(matches map[string][]string, outputPath string) error {
	supervisor := &ResolveSupervisor{}
	ctx := context.Background()
	if err := supervisor.EnsureRunning(ctx); err != nil {
		return fmt.Errorf("failed to start DaVinci Resolve: %v", err)
	}
	defer supervisor.Stop()

	if err := waitForResolveInitialization(ctx, 60*time.Second); err != nil {
		return fmt.Errorf("failed to wait for Resolve initialization: %v", err)
	}

	var leftPath, rightPath string
	for _, files := range matches {
		if len(files) >= 2 {
			leftPath = files[0]
			rightPath = files[1]
		}
		cmd := exec.Command("python3", "resolve/assets/post.py", leftPath, rightPath, outputPath)

		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return fmt.Errorf("failed to get stdout: %v", err)
		}

		if err := cmd.Start(); err != nil {
			return fmt.Errorf("failed to start script: %v", err)
		}

		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			log.Printf("[PYTHON] %s", scanner.Text())
		}
		if err := scanner.Err(); err != nil {
			return fmt.Errorf("error reading output: %v", err)
		}
		if err := cmd.Wait(); err != nil {
			return fmt.Errorf("script error: %v", err)
		}
		return nil
	}
	return fmt.Errorf("no valid matches found for processing")
}

// secureErasePartition performs a secure erase on a partition
func secureErasePartition(p Partition) error {
	log.Printf("Performing secure erase on partition %s (%s)...", p.Identifier, p.Name)
	if err := p.Unmount(); err != nil {
		return fmt.Errorf("error unmounting partition before erase: %v", err)
	}
	cmd := exec.Command("diskutil", "secureErase", "1", p.Identifier)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("error performing secure erase: %v\nOutput: %s", err, string(output))
	}
	log.Printf("Secure erase output: %s", string(output))
	return nil
}
