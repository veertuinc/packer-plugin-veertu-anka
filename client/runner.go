package client

import (
	"context"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/hashicorp/packer-plugin-sdk/packer"
)

const runnerWaitDelay = 1 * time.Second

type Runner struct {
	ctx     context.Context
	params  RunParams
	cmd     *exec.Cmd
	started time.Time
}

func NewRunner(params RunParams) *Runner {
	return NewRunnerContext(context.Background(), params)
}

func NewRunnerContext(ctx context.Context, params RunParams) *Runner {
	if ctx == nil {
		ctx = context.Background()
	}

	args := []string{}

	if params.Debug {
		args = append(args, "--log-level", "debug")
	}

	if params.Stdout == nil {
		params.Stdout = os.Stdout
	}

	if params.Stderr == nil {
		params.Stderr = os.Stderr
	}

	args = append(args, "run")

	if params.Volume != "" {
		args = append(args, "-v", params.Volume)
	} else {
		args = append(args, "-n")
	}

	if params.WaitForTimeSync {
		args = append(args, "--wait-time")
	}

	args = append(args, params.VMName)
	args = append(args, "sh")
	args = append(args, "-s")

	cmd := exec.CommandContext(ctx, ankaExecutable, args...)
	cmd.Stdout = params.Stdout
	cmd.Stderr = params.Stderr
	cmd.WaitDelay = runnerWaitDelay

	return &Runner{
		ctx:    ctx,
		params: params,
		cmd:    cmd,
	}
}

func (r *Runner) contextOrError(err error) error {
	if err != nil && r.ctx != nil && r.ctx.Err() != nil {
		return r.ctx.Err()
	}
	return err
}

func (r *Runner) Start() error {
	log.Printf("Starting command: %s", strings.Join(r.cmd.Args, " "))
	r.started = time.Now()

	stdin, err := r.cmd.StdinPipe()
	if err != nil {
		return err
	}

	defer stdin.Close()

	err = r.cmd.Start()
	if err != nil {
		return r.contextOrError(err)
	}

	cmdString := strings.Join(r.params.Command, " ")

	log.Print("Executing: ", cmdString)

	_, err = stdin.Write([]byte(cmdString))
	return r.contextOrError(err)
}

func (r *Runner) Wait() (int, error) {
	err := r.cmd.Wait()

	log.Printf("Command finished in %s %v", time.Since(r.started), err)

	return getExitCode(err), r.contextOrError(err)
}

// GetExitCode extracts an exit code from an error where the platform supports it,
// otherwise returns 0 for no error and 1 for an error
func getExitCode(err error) int {
	if err == nil {
		return 0
	}

	eerr, ok := err.(*exec.ExitError)
	if ok {
		code := eerr.ExitCode()
		if code == 125 {
			code = packer.CmdDisconnect
		}

		return code
	}

	return 1
}
