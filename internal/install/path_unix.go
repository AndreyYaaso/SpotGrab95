//go:build !windows

package install

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	pathBlockStart = "# >>> spotgrab95 >>>"
	pathBlockEnd   = "# <<< spotgrab95 <<<"
)

func binaryName() string { return "spotgrab" }

func defaultBinDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "bin"), nil
}

func toolHint(tool string) string {
	switch tool {
	case "yt-dlp":
		return "yt-dlp: pipx install yt-dlp (or your package manager)"
	case "ffmpeg":
		return "ffmpeg: install it with your package manager (for example apt install ffmpeg or brew install ffmpeg)"
	}
	return tool + ": install it and add it to PATH"
}

func shQuote(s string) string {
	safe := s != ""
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("/._-+:@%=", r) {
			continue
		}
		safe = false
		break
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func pathBlock(dir string) string {
	q := shQuote(dir)
	return pathBlockStart + "\n" +
		"case \":$PATH:\" in\n" +
		"  *:" + q + ":*) ;;\n" +
		"  *) export PATH=\"" + dir + ":$PATH\" ;;\n" +
		"esac\n" +
		pathBlockEnd + "\n"
}

func fishFile(home string) string {
	return filepath.Join(home, ".config", "fish", "conf.d", "spotgrab95.fish")
}

func fishLine(dir string) string {
	return "fish_add_path " + shQuote(dir) + "\n"
}

// shellRC picks the startup file for the user's shell.
func shellRC(home string) (string, bool) {
	shell := strings.ToLower(filepath.Base(os.Getenv("SHELL")))
	switch {
	case strings.Contains(shell, "zsh"):
		return filepath.Join(home, ".zshrc"), false
	case strings.Contains(shell, "bash"):
		if _, err := os.Stat(filepath.Join(home, ".bashrc")); err == nil {
			return filepath.Join(home, ".bashrc"), false
		}
		return filepath.Join(home, ".profile"), false
	case strings.Contains(shell, "fish"):
		return fishFile(home), true
	default:
		return filepath.Join(home, ".profile"), false
	}
}

// ensureBlock writes or replaces the marked block in a file.
func ensureBlock(path, block string) (bool, error) {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	text := string(old)
	next := text
	if i := strings.Index(text, pathBlockStart); i >= 0 {
		if j := strings.Index(text[i:], pathBlockEnd); j >= 0 {
			end := i + j + len(pathBlockEnd)
			if end < len(text) && text[end] == '\n' {
				end++
			}
			next = text[:i] + block + text[end:]
		} else {
			next = text + "\n" + block
		}
	} else {
		if next != "" && !strings.HasSuffix(next, "\n") {
			next += "\n"
		}
		if next != "" {
			next += "\n"
		}
		next += block
	}
	if next == text {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.WriteFile(path, []byte(next), mode); err != nil {
		return false, err
	}
	return true, nil
}

// removeBlock deletes the marked block if it belongs to dir.
func removeBlock(path, dir string) (bool, error) {
	old, err := os.ReadFile(path)
	if err != nil {
		return false, nil
	}
	text := string(old)
	i := strings.Index(text, pathBlockStart)
	if i < 0 {
		return false, nil
	}
	j := strings.Index(text[i:], pathBlockEnd)
	if j < 0 {
		return false, nil
	}
	end := i + j + len(pathBlockEnd)
	if end < len(text) && text[end] == '\n' {
		end++
	}
	block := text[i:end]
	if !strings.Contains(block, dir) {
		return false, nil
	}
	next := text[:i]
	if end < len(text) && strings.HasPrefix(next, "\n") {
		next = strings.TrimSuffix(next, "\n")
	}
	next += text[end:]
	next = strings.TrimRight(next, "\n\n")
	next = strings.TrimRight(next, "\n") + "\n"
	if strings.TrimSpace(next) == "" {
		next = ""
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.WriteFile(path, []byte(next), mode); err != nil {
		return false, err
	}
	return true, nil
}

func addToUserPath(dir string) (bool, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return false, err
	}
	rc, fish := shellRC(home)
	if fish {
		if current, err := os.ReadFile(rc); err == nil {
			if strings.Contains(string(current), dir) {
				return false, nil
			}
		}
		return ensureBlock(rc, pathBlockStart+"\n"+fishLine(dir)+pathBlockEnd+"\n")
	}
	return ensureBlock(rc, pathBlock(dir))
}

func removeFromUserPath(dir string) (bool, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return false, err
	}
	changed := false
	for _, rc := range []string{
		filepath.Join(home, ".bashrc"),
		filepath.Join(home, ".zshrc"),
		filepath.Join(home, ".profile"),
		fishFile(home),
	} {
		ok, err := removeBlock(rc, dir)
		if err != nil {
			return changed, fmt.Errorf("%s: %w", rc, err)
		}
		changed = changed || ok
	}
	return changed, nil
}
