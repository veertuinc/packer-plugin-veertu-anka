package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func useFakeAnkaExecutable(t *testing.T, scriptBody string) string {
	t.Helper()

	fakeScriptPath := filepath.Join(t.TempDir(), "fake-anka")
	assert.NilError(t, os.WriteFile(fakeScriptPath, []byte(scriptBody), 0755))

	previousExecutable := ankaExecutable
	ankaExecutable = fakeScriptPath
	t.Cleanup(func() {
		ankaExecutable = previousExecutable
	})

	return fakeScriptPath
}

func waitForRunnerPIDFile(t *testing.T, pidFilePath string, timeout time.Duration) int {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		rawPID, err := os.ReadFile(pidFilePath)
		if err == nil {
			trimmedPID := strings.TrimSpace(string(rawPID))
			if trimmedPID != "" {
				parsedPID, parseErr := strconv.Atoi(trimmedPID)
				assert.NilError(t, parseErr)
				return parsedPID
			}
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("timed out waiting for fake anka PID file %s", pidFilePath)
	return 0
}

func TestAnkaClientRunContextCancelsBlockingProcess(t *testing.T) {
	pidFilePath := filepath.Join(t.TempDir(), "blocking-anka.pid")
	blockingScript := fmt.Sprintf("#!/bin/sh\necho $$ > %q\nexec /bin/sleep 30\n", pidFilePath)
	useFakeAnkaExecutable(t, blockingScript)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	type runResult struct {
		exitCode int
		err      error
	}
	runResultCh := make(chan runResult, 1)

	ankaClient := &AnkaClient{}
	go func() {
		exitCode, err := ankaClient.RunContext(ctx, RunParams{
			VMName:  "test-vm",
			Command: []string{"echo", "hello"},
			Stdout:  io.Discard,
			Stderr:  io.Discard,
		})
		runResultCh <- runResult{exitCode: exitCode, err: err}
	}()

	blockingProcessPID := waitForRunnerPIDFile(t, pidFilePath, 2*time.Second)
	t.Cleanup(func() {
		_ = syscall.Kill(blockingProcessPID, syscall.SIGKILL)
	})

	cancel()

	select {
	case result := <-runResultCh:
		assert.Assert(t, result.exitCode != 0)
		assert.Assert(t, errors.Is(result.err, context.Canceled), "expected context.Canceled, got %v", result.err)
	case <-time.After(2 * time.Second):
		t.Fatal("RunContext did not return promptly after context cancellation")
	}
}

func TestAnkaClientRunContextAlreadyCancelled(t *testing.T) {
	useFakeAnkaExecutable(t, "#!/bin/sh\nexit 0\n")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	ankaClient := &AnkaClient{}
	exitCode, err := ankaClient.RunContext(ctx, RunParams{
		VMName:  "test-vm",
		Command: []string{"true"},
		Stdout:  io.Discard,
		Stderr:  io.Discard,
	})

	assert.Equal(t, 1, exitCode)
	assert.Assert(t, errors.Is(err, context.Canceled), "expected context.Canceled, got %v", err)
}

func TestNewRunnerContextNilFallsBackToBackground(t *testing.T) {
	useFakeAnkaExecutable(t, "#!/bin/sh\ncat\n")

	var stdoutBuffer bytes.Buffer
	runner := NewRunnerContext(nil, RunParams{
		VMName:  "test-vm",
		Command: []string{"echo", "ready"},
		Stdout:  &stdoutBuffer,
		Stderr:  io.Discard,
	})

	assert.Equal(t, runnerWaitDelay, runner.cmd.WaitDelay)
	assert.NilError(t, runner.Start())

	exitCode, err := runner.Wait()
	assert.NilError(t, err)
	assert.Equal(t, 0, exitCode)
	assert.Equal(t, "echo ready", stdoutBuffer.String())
}
