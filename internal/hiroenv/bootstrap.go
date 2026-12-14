package hiroenv

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	hirobridge "amdl/internal/hiro_bridge"
)

// installBridge updates only embedded program files, leaving state and the venv intact.
func installBridge(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return fs.WalkDir(hirobridge.Assets, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		dest := filepath.Join(dir, filepath.FromSlash(name))
		if entry.IsDir() {
			return os.MkdirAll(dest, 0700)
		}
		data, err := hirobridge.Assets.ReadFile(name)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0600)
	})
}

type runtimeAsset struct{ triple, digest string }

var runtimeAssets = map[string]runtimeAsset{
	"darwin/amd64":  {"x86_64-apple-darwin", "d642d077d284f2cb95c9ddef23f186257f3383ea6a8d249c54cb4129f6f0a88e"},
	"darwin/arm64":  {"aarch64-apple-darwin", "d23c2f686408b109ed02e3ad3aa23cbd7dcc2da2cc98b52a7992f1b368a74d97"},
	"linux/amd64":   {"x86_64-unknown-linux-gnu", "cd959f38722c05b785b263c2514ef9fae32ee0f216de415986e673d6af73dda7"},
	"linux/arm64":   {"aarch64-unknown-linux-gnu", "8a128b065cf47c8bc1a1d2174b590e5a0243f0d9fb70387b006d78129f4934a1"},
	"windows/amd64": {"x86_64-pc-windows-msvc", "f9dad5bbd14035202bf9598e2032ac15d3036b6ab3e1acaaa13d3f9986168b82"},
	"windows/arm64": {"aarch64-pc-windows-msvc", "4b3ad08eb81c6a92a6f2311f2acaf9c38f00e2c73c87c7985c4a42d6062bfc2c"},
}

func portablePython(dir string) (string, error) {
	asset, ok := runtimeAssets[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		return "", fmt.Errorf("automatic Python installation is unavailable on %s/%s; install Python 3.10 or newer", runtime.GOOS, runtime.GOARCH)
	}
	final := filepath.Join(dir, "python-3.12.16")
	exe := filepath.Join(final, "python", "bin", "python3.12")
	if runtime.GOOS == "windows" {
		exe = filepath.Join(final, "python", "python.exe")
	}
	if _, err := os.Stat(exe); err == nil {
		return exe, nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(dir, ".python-install-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	name := "cpython-3.12.16+20261211-" + asset.triple + "-install_only.tar.gz"
	url := "https://github.com/astral-sh/python-build-standalone/releases/download/20261211/" + name
	fmt.Fprintln(os.Stderr, "Downloading a verified Python runtime for Hiro setup...")
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Python download returned %s", resp.Status)
	}
	archive := filepath.Join(tmp, "python.tar.gz")
	f, err := os.Create(archive)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hash), io.LimitReader(resp.Body, 200<<20+1))
	closeErr := f.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n > 200<<20 {
		return "", fmt.Errorf("Python archive too large")
	}
	if hex.EncodeToString(hash.Sum(nil)) != asset.digest {
		return "", fmt.Errorf("Python archive checksum mismatch")
	}
	f, err = os.Open(archive)
	if err != nil {
		return "", err
	}
	defer f.Close()
	unpack := filepath.Join(tmp, "unpack")
	if err = os.Mkdir(unpack, 0700); err != nil {
		return "", err
	}
	if err = extractRuntime(f, unpack); err != nil {
		return "", err
	}
	if _, err = os.Stat(filepath.Join(unpack, "python")); err != nil {
		return "", fmt.Errorf("invalid Python archive: %w", err)
	}
	if err = os.Rename(unpack, final); err != nil {
		return "", err
	}
	return exe, nil
}

func extractRuntime(source io.Reader, dest string) error {
	gz, err := gzip.NewReader(source)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	type link struct{ path, target string }
	var links []link
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		clean := filepath.Clean(filepath.FromSlash(h.Name))
		if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("unsafe archive path %q", h.Name)
		}
		path := filepath.Join(dest, clean)
		switch h.Typeflag {
		case tar.TypeDir:
			if err = os.MkdirAll(path, 0700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			total += h.Size
			if h.Size < 0 || total > 1<<30 {
				return fmt.Errorf("Python archive expands beyond limit")
			}
			if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return err
			}
			f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, os.FileMode(h.Mode)&0700)
			if e != nil {
				return e
			}
			_, e = io.Copy(f, tr)
			c := f.Close()
			if e != nil {
				return e
			}
			if c != nil {
				return c
			}
		case tar.TypeSymlink:
			target := filepath.Clean(filepath.Join(filepath.Dir(clean), filepath.FromSlash(h.Linkname)))
			if filepath.IsAbs(h.Linkname) || target == ".." || strings.HasPrefix(target, ".."+string(filepath.Separator)) {
				return fmt.Errorf("unsafe archive symlink %q", h.Name)
			}
			links = append(links, link{path, h.Linkname})
		default:
			return fmt.Errorf("unsupported Python archive entry %q", h.Name)
		}
	}
	for _, l := range links {
		if err := os.MkdirAll(filepath.Dir(l.path), 0700); err != nil {
			return err
		}
		if err := os.Symlink(l.target, l.path); err != nil {
			return err
		}
	}
	return nil
}

func preparePython(paths Paths) (string, error) {
	if override := os.Getenv("AMDL_HIRO_PYTHON"); override != "" {
		return override, nil
	}
	venv := filepath.Join(filepath.Dir(paths.Bridge), ".venv")
	py := filepath.Join(venv, "bin", "python")
	if runtime.GOOS == "windows" {
		py = filepath.Join(venv, "Scripts", "python.exe")
	}
	if _, err := os.Stat(py); err != nil {
		var base string
		for _, candidate := range []string{"python3", "python"} {
			if p, err := exec.LookPath(candidate); err == nil && exec.Command(p, "-c", "import sys; assert (3, 12) <= sys.version_info < (3, 15)").Run() == nil {
				base = p
				break
			}
		}
		if base == "" {
			var err error
			base, err = portablePython(filepath.Join(filepath.Dir(paths.Bridge), "runtime"))
			if err != nil {
				return "", err
			}
		}
		fmt.Fprintln(os.Stderr, "Creating the Hiro Python environment...")
		cmd := exec.Command(base, "-m", "venv", venv)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("create Python environment: %w", err)
		}
	}
	fmt.Fprintln(os.Stderr, "Installing Hiro's Python dependencies...")
	cmd := exec.Command(py, "-m", "pip", "install", "--disable-pip-version-check", "-r", filepath.Join(filepath.Dir(paths.Bridge), "requirements.lock"))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("install Python dependencies: %w", err)
	}
	return py, nil
}
