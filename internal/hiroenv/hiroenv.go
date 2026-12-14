// Package hiroenv discovers the local Hiro bridge without requiring shell exports.
package hiroenv

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

type Paths struct{ Bridge, Python, State string }

// Discover searches the working directory and executable directory. Environment
// overrides remain supported for installations outside the source checkout.
func Discover() (Paths, error) {
	bridge := os.Getenv("AMDL_HIRO_BRIDGE")
	if bridge == "" {
		candidates := []string{filepath.Join("internal", "hiro_bridge", "bridge.py")}
		if exe, err := os.Executable(); err == nil {
			candidates = append(candidates, filepath.Join(filepath.Dir(exe), "internal", "hiro_bridge", "bridge.py"))
		}
		for _, candidate := range candidates {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				bridge = candidate
				break
			}
		}
	}
	if bridge == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			return Paths{}, err
		}
		bridge = filepath.Join(root, "am-dl", "hiro", "bridge.py")
	}
	bridge, err := filepath.Abs(bridge)
	if err != nil {
		return Paths{}, err
	}
	if override := os.Getenv("AMDL_HIRO_BRIDGE"); override != "" {
		if info, err := os.Stat(bridge); err != nil || info.IsDir() {
			return Paths{}, fmt.Errorf("Hiro bridge not found at %s", bridge)
		}
	}
	dir := filepath.Dir(bridge)
	python := os.Getenv("AMDL_HIRO_PYTHON")
	if python == "" {
		python = filepath.Join(dir, ".venv", "bin", "python")
		if runtime.GOOS == "windows" {
			python = filepath.Join(dir, ".venv", "Scripts", "python.exe")
		}
		if _, err := os.Stat(python); err != nil {
			python = "python3"
		}
	}
	state := os.Getenv("AMDL_HIRO_STATE")
	if state == "" {
		state = filepath.Join(dir, "state")
	}
	state, err = filepath.Abs(state)
	if err != nil {
		return Paths{}, err
	}
	return Paths{Bridge: bridge, Python: python, State: state}, nil
}

// Activate configures the process when explicitly requested or when a saved
// session is present. It never validates credentials or contacts the service.
func Activate() error {
	paths, err := Discover()
	if err != nil {
		if os.Getenv("AMDL_HIRO_STATE") != "" {
			return err
		}
		return nil
	}
	if os.Getenv("AMDL_HIRO_STATE") == "" {
		if info, err := os.Stat(filepath.Join(paths.State, "session.json")); err != nil || info.IsDir() {
			return nil
		}
	}
	if isEmbeddedLocation(paths.Bridge) {
		if err := installBridge(filepath.Dir(paths.Bridge)); err != nil {
			return fmt.Errorf("update Hiro bridge: %w", err)
		}
	}
	for name, value := range map[string]string{"AMDL_HIRO_STATE": paths.State, "AMDL_HIRO_BRIDGE": paths.Bridge, "AMDL_HIRO_PYTHON": paths.Python} {
		if os.Getenv(name) == "" {
			if err := os.Setenv(name, value); err != nil {
				return err
			}
		}
	}
	return nil
}

func Setup() error {
	paths, err := Discover()
	if err != nil {
		return err
	}
	if _, err := os.Stat(paths.Bridge); os.IsNotExist(err) || isEmbeddedLocation(paths.Bridge) {
		if err := installBridge(filepath.Dir(paths.Bridge)); err != nil {
			return fmt.Errorf("install Hiro bridge: %w", err)
		}
	}
	python, err := preparePython(paths)
	if err != nil {
		return err
	}
	cmd := exec.Command(python, paths.Bridge, "setup", "--state", paths.State)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// isEmbeddedLocation identifies the automatically managed bridge, never an explicit override.
func isEmbeddedLocation(bridge string) bool {
	if os.Getenv("AMDL_HIRO_BRIDGE") != "" {
		return false
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return false
	}
	return bridge == filepath.Join(dir, "am-dl", "hiro", "bridge.py")
}
