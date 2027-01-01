// Package install implements "spotgrab install": it builds the CLI and puts
// the spotgrab command on the user's PATH so tracks can be downloaded from any
// terminal.
package install

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Options controls Run.
type Options struct {
	BinDir    string
	SrcDir    string
	NoPath    bool
	Uninstall bool
	Stdout    io.Writer
	Stderr    io.Writer
}

// Command parses install/uninstall flags and runs the installer.
func Command(ctx context.Context, args []string) error {
	o := Options{Stdout: os.Stdout, Stderr: os.Stderr}
	fs := flag.NewFlagSet("spotgrab install", flag.ContinueOnError)
	fs.SetOutput(o.Stderr)
	fs.StringVar(&o.BinDir, "bin-dir", "", "install folder (default: user programs folder)")
	fs.StringVar(&o.SrcDir, "src", "", "SpotGrab95 source folder (default: current folder)")
	fs.BoolVar(&o.NoPath, "no-path", false, "do not update PATH")
	fs.BoolVar(&o.Uninstall, "uninstall", false, "remove the installed command")
	fs.Usage = func() {
		fmt.Fprintln(o.Stderr, "Usage: spotgrab install [--bin-dir DIR] [--src DIR] [--no-path]")
		fmt.Fprintln(o.Stderr, "       spotgrab uninstall [--bin-dir DIR]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument: %s", fs.Arg(0))
	}
	return Run(ctx, o)
}

// Run builds and installs the CLI, or removes it when Uninstall is set.
func Run(ctx context.Context, o Options) error {
	if o.Stdout == nil {
		o.Stdout = os.Stdout
	}
	if o.Stderr == nil {
		o.Stderr = os.Stderr
	}
	fmt.Fprintln(o.Stdout)
	fmt.Fprintln(o.Stdout, Banner)
	fmt.Fprintln(o.Stdout)

	binDir := o.BinDir
	if binDir == "" {
		d, err := defaultBinDir()
		if err != nil {
			return err
		}
		binDir = d
	}
	abs, err := filepath.Abs(binDir)
	if err != nil {
		return err
	}
	binDir = abs
	dest := filepath.Join(binDir, binaryName())

	if o.Uninstall {
		return uninstall(o, binDir, dest)
	}

	src, err := findSourceRoot(o.SrcDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(o.Stdout, "[1/3] Building spotgrab from %s ...\n", src)
	buildDir, err := os.MkdirTemp("", "spotgrab-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(buildDir)
	built := filepath.Join(buildDir, binaryName())
	if err := build(ctx, src, built, o.Stderr); err != nil {
		return err
	}

	fmt.Fprintf(o.Stdout, "[2/3] Installing to %s\n", dest)
	if err := installBinary(built, binDir, dest); err != nil {
		return err
	}

	fmt.Fprintln(o.Stdout, "[3/3] Updating PATH")
	if o.NoPath {
		fmt.Fprintln(o.Stdout, "  Skipped (--no-path). Add this folder to PATH manually:")
		fmt.Fprintln(o.Stdout, "  "+binDir)
	} else if changed, err := addToUserPath(binDir); err != nil {
		fmt.Fprintf(o.Stderr, "  Warning: could not update PATH: %v\n", err)
		fmt.Fprintln(o.Stderr, "  Add this folder to PATH manually: "+binDir)
	} else if changed {
		fmt.Fprintf(o.Stdout, "  Added %s to the user PATH.\n", binDir)
	} else {
		fmt.Fprintf(o.Stdout, "  Already in the user PATH: %s\n", binDir)
	}

	checkTools(o.Stdout)

	if out, err := exec.CommandContext(ctx, dest, "--version").Output(); err == nil {
		if version := strings.TrimSpace(string(out)); version != "" {
			fmt.Fprintf(o.Stdout, "\nInstalled: %s (%s)\n", dest, version)
		} else {
			fmt.Fprintf(o.Stdout, "\nInstalled: %s\n", dest)
		}
	} else {
		fmt.Fprintf(o.Stdout, "\nInstalled: %s\n", dest)
	}
	fmt.Fprintln(o.Stdout, "Open a new terminal window, then run:")
	fmt.Fprintln(o.Stdout, `  spotgrab "https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT" -f mp3`)
	fmt.Fprintln(o.Stdout, `  spotgrab "https://open.spotify.com/track/..." -f flac -o <folder>`)
	fmt.Fprintln(o.Stdout, `  spotgrab --help`)
	fmt.Fprintln(o.Stdout, `Files are saved to .\downloads unless you pass -o DIR.`)
	return nil
}

func uninstall(o Options, binDir, dest string) error {
	removed := false
	if err := os.Remove(dest); err == nil {
		removed = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if entries, err := os.ReadDir(binDir); err == nil && len(entries) == 0 {
		_ = os.Remove(binDir)
	}
	if removed {
		fmt.Fprintf(o.Stdout, "Removed %s\n", dest)
	} else {
		fmt.Fprintf(o.Stdout, "Nothing to remove at %s\n", dest)
	}
	if !o.NoPath {
		changed, err := removeFromUserPath(binDir)
		if err != nil {
			fmt.Fprintf(o.Stderr, "Warning: could not update PATH: %v\n", err)
		} else if changed {
			fmt.Fprintln(o.Stdout, "Removed the install folder from PATH.")
		}
	}
	return nil
}

// findSourceRoot walks up from dir looking for the SpotGrab95 repository.
func findSourceRoot(dir string) (string, error) {
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		dir = wd
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := abs; ; d = filepath.Dir(d) {
		if isSourceRoot(d) {
			return d, nil
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
	}
	return "", errors.New("SpotGrab95 source folder not found: run this command from the repository or pass --src DIR")
}

func isSourceRoot(dir string) bool {
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	foundModule := false
	for _, line := range strings.Split(string(mod), "\n") {
		if strings.TrimSpace(line) == "module spotgrab95" {
			foundModule = true
			break
		}
	}
	if !foundModule {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, "cmd", "spotgrab", "main.go"))
	return err == nil
}

func build(ctx context.Context, src, out string, stderr io.Writer) error {
	goBin, err := exec.LookPath("go")
	if err != nil {
		return errors.New("Go toolchain not found: install Go 1.24+ and make sure it is on PATH")
	}
	cmd := exec.CommandContext(ctx, goBin, "build", "-trimpath", "-ldflags", "-s -w", "-o", out, "./cmd/spotgrab")
	cmd.Dir = src
	cmd.Stdout = stderr
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build failed: %w", err)
	}
	return nil
}

// installBinary copies built next to dest and renames it into place.
func installBinary(built, dir, dest string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(built)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".spotgrab-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o755); err != nil && !errors.Is(err, os.ErrPermission) {
		return err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return fmt.Errorf("cannot replace %s (close running spotgrab processes and retry): %w", dest, err)
	}
	return nil
}

func checkTools(w io.Writer) {
	var missing []string
	for _, tool := range []string{"yt-dlp", "ffmpeg"} {
		if _, err := exec.LookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	if len(missing) > 0 {
		fmt.Fprintf(w, "\nWarning: required tools not found on PATH: %s\n", strings.Join(missing, ", "))
		for _, tool := range missing {
			fmt.Fprintln(w, "  "+toolHint(tool))
		}
		return
	}
	for _, js := range []string{"node", "deno", "bun"} {
		if _, err := exec.LookPath(js); err == nil {
			return
		}
	}
	fmt.Fprintln(w, "\nNote: yt-dlp may need Node.js, Deno or Bun as a JavaScript runtime.")
}
