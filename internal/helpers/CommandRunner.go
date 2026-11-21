package helpers

import (
	"context"
	"errors"
	"os/exec"

	"raindrop-floccus-sync/internal/models"
)

type CommandRunner struct{}

func (CommandRunner) Run(ctx context.Context, name string, args []string, dir string, environment map[string]string) (models.CommandResult, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = cmd.Environ()
	for k, v := range environment {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	// Clients never log stderr: Git/SSH can echo URLs or credentials.
	output, err := cmd.Output()
	result := models.CommandResult{Output: string(output)}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			result.ExitCode = exit.ExitCode()
			result.StandardError = string(exit.Stderr)
			return result, nil
		}
		return result, &models.Failure{Message: "Unable to start external command.", Transient: true}
	}
	return result, nil
}
