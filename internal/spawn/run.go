package spawn

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)

// RunClaude execs `claudePath` with the given args, transparently piping
// stdin/stdout/stderr. The caller-provided extraEnv map is merged on top of
// the parent process's env (extra keys override parent values).
//
// Returns the subprocess exit code (0 on clean exit, non-zero on error).
// Caller-controlled cleanup (e.g. proxy shutdown) should be done by the caller
// before/after this call.
func RunClaude(claudePath string, args []string, extraEnv map[string]string) (int, error) {
	if claudePath == "" {
		return 1, errors.New("spawn.RunClaude: empty claudePath")
	}

	cmd := exec.Command(claudePath, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = mergeEnv(os.Environ(), extraEnv)

	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), nil
		}
		return 1, fmt.Errorf("spawn claude: %w", err)
	}
	return 0, nil
}

func mergeEnv(parent []string, extras map[string]string) []string {
	out := make([]string, 0, len(parent)+len(extras))
	seen := make(map[string]bool, len(extras))
	for _, kv := range parent {
		for k := range extras {
			if hasEnvKey(kv, k) {
				seen[k] = true
				out = append(out, k+"="+extras[k])
				goto next
			}
		}
		out = append(out, kv)
	next:
	}
	for k, v := range extras {
		if !seen[k] {
			out = append(out, k+"="+v)
		}
	}
	return out
}

func hasEnvKey(kv, key string) bool {
	if len(kv) < len(key)+1 {
		return false
	}
	return kv[:len(key)] == key && kv[len(key)] == '='
}
