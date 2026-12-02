package ops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/doguyilmaz/aims/internal/config"
	"github.com/doguyilmaz/aims/internal/fsx"
	"github.com/doguyilmaz/aims/internal/schedule"
	"github.com/doguyilmaz/aims/internal/tools"
)

// Windows Task Scheduler starts an executable with the user's default
// environment. Keep its selected paths in one per-user file, like the task.
func scheduledEnvPath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "aims", "keepalive-env.json"), nil
}

func installScheduledKeepAlive(job schedule.Job) (string, error) {
	path, err := scheduledEnvPath()
	if err != nil {
		return "", err
	}
	var target string
	err = fsx.WithLock(path, func() error {
		old, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		job.Env[config.HomeVar] = config.Home()
		if err := fsx.WriteJSON(path, job.Env, 0o600); err != nil {
			return err
		}
		job.Command = append(job.Command, "--scheduled")
		target, err = schedule.Install(job)
		if err != nil {
			var restore error
			if old == nil {
				restore = os.Remove(path)
			} else {
				restore = fsx.WriteFile(path, old, 0o600)
			}
			return errors.Join(err, restore)
		}
		return nil
	})
	return target, err
}

func uninstallScheduledKeepAlive() (target string, found bool, err error) {
	path, err := scheduledEnvPath()
	if err != nil {
		return "", false, err
	}
	err = fsx.WithLock(path, func() error {
		var removeErr error
		target, found, removeErr = schedule.Uninstall(KeepAliveName)
		if removeErr != nil {
			return removeErr
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	})
	return
}

// LoadScheduledEnvironment restores the paths selected at keepalive setup.
func LoadScheduledEnvironment() error {
	path, err := scheduledEnvPath()
	if err != nil {
		return err
	}
	var env map[string]string
	if _, err := fsx.ReadJSON(path, &env); err != nil {
		return err
	}
	if !filepath.IsAbs(env[config.HomeVar]) {
		return fmt.Errorf("scheduled aims home is missing or invalid; run aims keepalive on again")
	}
	for _, key := range append([]string{config.HomeVar, "PATH"}, providerBinKeys()...) {
		if v, ok := env[key]; ok {
			if err := os.Setenv(key, v); err != nil {
				return err
			}
		}
	}
	return nil
}

func providerBinKeys() []string {
	keys := []string{"AIMS_KIRO_BIN", "AIMS_GROK_BIN", "AIMS_OPENCODE_BIN"}
	for _, a := range tools.All() {
		keys = append(keys, a.Layout().BinEnv)
	}
	return keys
}
