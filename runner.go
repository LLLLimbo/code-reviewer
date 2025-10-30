package main

import (
	"bufio"
	"context"
	"log"
	"os/exec"
	"strings"
	"time"
)

// Runner defines strategy for different provider CLIs
type Runner interface {
	Run(prompt string, workDir string, timeout time.Duration) error
	Name() string
}

// ClaudeRunner keeps existing behavior
type ClaudeRunner struct{}

func (ClaudeRunner) Run(prompt string, workDir string, timeout time.Duration) error {
	return startClaudeArgs([]string{"--verbose", "--permission-mode", "bypassPermissions", "-p", prompt}, workDir, timeout)
}
func (ClaudeRunner) Name() string { return "claude" }

// QoderRunner implements qodercli invocation
// Example: qodercli --print <prompts> --allowed-tools=READ,WRITE --yolo
type QoderRunner struct{}

func (QoderRunner) Run(prompt string, workDir string, timeout time.Duration) error {
	return startQoderArgs([]string{"--print", prompt, "--allowed-tools=READ,WRITE", "--yolo"}, workDir, timeout)
}
func (QoderRunner) Name() string { return "qodercli" }

// CodexRunner implements codex invocation
// Example: codex exec <prompts>
type CodexRunner struct{}

func (CodexRunner) Run(prompt string, workDir string, timeout time.Duration) error {
	return startCodexArgs([]string{"--yolo", "--sandbox", "workspace-write", "exec", "--skip-git-repo-check", prompt}, workDir, timeout)
}
func (CodexRunner) Name() string { return "codex" }

func getRunner(cfg Config) Runner {
	switch strings.ToLower(strings.TrimSpace(cfg.Provider.CLI)) {
	case "qodercli":
		return QoderRunner{}
	case "codex":
		return CodexRunner{}
	case "claude", "":
		return ClaudeRunner{}
	default:
		// Fallback to claude to preserve previous behavior
		return ClaudeRunner{}
	}
}

// startClaude runs `claude -p <prompt>` in the specified working directory and streams output
func startClaude(prompt string, workDir string) error {
	cmd := exec.Command("claude", "--permission-mode", "bypassPermissions", "-p", prompt)
	cmd.Dir = workDir

	// Capture stdout/stderr so we can mirror them into our program logs.
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		return err
	}
	log.Printf("started claude in %s (pid=%d)", workDir, cmd.Process.Pid)

	// Stream claude's stdout to our logs in real-time
	go func() {
		sc := bufio.NewScanner(stdoutPipe)
		for sc.Scan() {
			log.Printf("[claude] %s", sc.Text())
		}
		if err := sc.Err(); err != nil {
			log.Printf("error reading claude stdout: %v", err)
		}
	}()

	// Stream claude's stderr to our logs in real-time
	go func() {
		sc := bufio.NewScanner(stderrPipe)
		for sc.Scan() {
			log.Printf("[claude:err] %s", sc.Text())
		}
		if err := sc.Err(); err != nil {
			log.Printf("error reading claude stderr: %v", err)
		}
	}()

	// Keep a goroutine waiting so process stays attached and we log exit
	go func() {
		err := cmd.Wait()
		if err != nil {
			log.Printf("claude exited with error: %v", err)
		} else {
			log.Printf("claude exited normally")
		}
	}()
	return nil
}

// startClaudeArgs runs `claude <args...>` in the specified working directory and streams output
// It will terminate the process automatically after the provided timeout (if > 0)
func startClaudeArgs(args []string, workDir string, timeout time.Duration) error {
	var (
		ctx    context.Context
		cancel context.CancelFunc
	)
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}
	defer cancel()

	cmd := exec.CommandContext(ctx, "claude", args...)
	// Only set working directory if provided; otherwise run in current process cwd
	if strings.TrimSpace(workDir) != "" {
		cmd.Dir = workDir
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	log.Printf("started claude in %s (pid=%d) with args: %v (timeout=%s)", workDir, cmd.Process.Pid, args, timeout)

	// Stream outputs concurrently
	go func() {
		sc := bufio.NewScanner(stdoutPipe)
		for sc.Scan() {
			log.Printf("[claude] %s", sc.Text())
		}
		if err := sc.Err(); err != nil {
			log.Printf("error reading claude stdout: %v", err)
		}
	}()
	go func() {
		sc := bufio.NewScanner(stderrPipe)
		for sc.Scan() {
			log.Printf("[claude:] %s", sc.Text())
		}
		if err := sc.Err(); err != nil {
			log.Printf("error reading claude stderr: %v", err)
		}
	}()

	// Wait synchronously until process exits or times out
	err = cmd.Wait()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			log.Printf("claude terminated due to timeout after %s", timeout)
		} else {
			log.Printf("claude exited with error: %v", err)
		}
		return err
	}
	log.Printf("claude exited normally")
	return nil
}

// startQoderArgs runs `qodercli <args...>` and streams output similar to startClaudeArgs
// It will terminate the process automatically after the provided timeout (if > 0)
func startQoderArgs(args []string, workDir string, timeout time.Duration) error {
	var (
		ctx    context.Context
		cancel context.CancelFunc
	)
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}
	defer cancel()

	cmd := exec.CommandContext(ctx, "qodercli", args...)
	if strings.TrimSpace(workDir) != "" {
		cmd.Dir = workDir
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	log.Printf("started qodercli in %s (pid=%d) with args: %v (timeout=%s)", workDir, cmd.Process.Pid, args, timeout)
	go func() {
		sc := bufio.NewScanner(stdoutPipe)
		for sc.Scan() {
			log.Printf("[qodercli] %s", sc.Text())
		}
		if err := sc.Err(); err != nil {
			log.Printf("error reading qodercli stdout: %v", err)
		}
	}()
	go func() {
		sc := bufio.NewScanner(stderrPipe)
		for sc.Scan() {
			log.Printf("[qodercli:] %s", sc.Text())
		}
		if err := sc.Err(); err != nil {
			log.Printf("error reading qodercli stderr: %v", err)
		}
	}()

	err = cmd.Wait()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			log.Printf("qodercli terminated due to timeout after %s", timeout)
		} else {
			log.Printf("qodercli exited with error: %v", err)
		}
		return err
	}
	log.Printf("qodercli exited normally")
	return nil
}

// startCodexArgs runs `codex <args...>` and streams output similar to startClaudeArgs and startQoderArgs
// It will terminate the process automatically after the provided timeout (if > 0)
func startCodexArgs(args []string, workDir string, timeout time.Duration) error {
	var (
		ctx    context.Context
		cancel context.CancelFunc
	)
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), timeout)
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}
	defer cancel()

	cmd := exec.CommandContext(ctx, "codex", args...)
	if strings.TrimSpace(workDir) != "" {
		cmd.Dir = workDir
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	log.Printf("started codex in %s (pid=%d) with args: %v (timeout=%s)", workDir, cmd.Process.Pid, args, timeout)
	go func() {
		sc := bufio.NewScanner(stdoutPipe)
		for sc.Scan() {
			log.Printf("[codex] %s", sc.Text())
		}
		if err := sc.Err(); err != nil {
			log.Printf("error reading codex stdout: %v", err)
		}
	}()
	go func() {
		sc := bufio.NewScanner(stderrPipe)
		for sc.Scan() {
			log.Printf("[codex:] %s", sc.Text())
		}
		if err := sc.Err(); err != nil {
			log.Printf("error reading codex stderr: %v", err)
		}
	}()

	err = cmd.Wait()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			log.Printf("codex terminated due to timeout after %s", timeout)
		} else {
			log.Printf("codex exited with error: %v", err)
		}
		return err
	}
	log.Printf("codex exited normally")
	return nil
}
