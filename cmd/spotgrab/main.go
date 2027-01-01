package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"spotgrab95/internal/install"
	"spotgrab95/internal/media"
	"spotgrab95/internal/model"
	"spotgrab95/internal/process"
	"spotgrab95/internal/server"
	"spotgrab95/internal/spotify"
	"spotgrab95/internal/youtube"
)

type options struct {
	media.Engine
	format, out                    string
	choose, best, show, dry, force bool
	limit                          int
	reader                         *bufio.Scanner
}

// maxVariants is how many YouTube variants are offered in the terminal.
const maxVariants = 4

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := execute(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func execute(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == "install" {
		return install.Command(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "uninstall" {
		return install.Command(ctx, append([]string{"--uninstall"}, args[1:]...))
	}
	if len(args) > 0 && args[0] == "serve" {
		bind := "127.0.0.1"
		if len(args) == 2 && args[1] == "--container" {
			bind = "0.0.0.0"
		}
		return server.Serve(ctx, bind)
	}
	o := options{reader: bufio.NewScanner(os.Stdin)}
	fs := flag.NewFlagSet("spotgrab", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "spotgrab install [--bin-dir DIR] [--src DIR] [--no-path]")
		fmt.Fprintln(fs.Output(), "spotgrab uninstall [--bin-dir DIR]")
		fmt.Fprintln(fs.Output(), "spotgrab serve | spotgrab [options] TARGET ...")
		fs.PrintDefaults()
	}
	for _, k := range []string{"f", "format"} {
		fs.StringVar(&o.format, k, "best", "best, video, mp3, m4a, opus, flac")
	}
	for _, k := range []string{"o", "outdir"} {
		fs.StringVar(&o.out, k, "downloads", "output folder")
	}
	fs.BoolVar(&o.choose, "choose", false, "pick one of the 4 variants interactively (default)")
	fs.BoolVar(&o.best, "best", false, "use the top match without asking")
	fs.BoolVar(&o.show, "show-candidates", false, "print ranked candidates")
	fs.BoolVar(&o.dry, "dry-run", false, "show matches only")
	fs.BoolVar(&o.force, "force", false, "replace existing output")
	fs.IntVar(&o.limit, "limit", 8, "search result count")
	cookies := fs.String("cookies", "", "yt-dlp cookies file")
	browser := fs.String("cookies-from-browser", "", "browser for yt-dlp cookies")
	version := fs.Bool("version", false, "print version")
	// Accept flags after a target, as the original CLI did.
	var targets, flags []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			targets = append(targets, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") {
			targets = append(targets, arg)
			continue
		}
		flags = append(flags, arg)
		switch strings.TrimLeft(arg, "-") {
		case "f", "format", "o", "outdir", "cookies", "cookies-from-browser", "limit":
			if i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		}
	}
	if err := fs.Parse(flags); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if *version {
		fmt.Println("SpotGrab95 Go 1.0")
		return nil
	}
	if len(targets) == 0 {
		fs.Usage()
		return errors.New("missing target")
	}
	switch o.format {
	case "best", "video", "mp3", "opus", "m4a", "flac":
	default:
		return errors.New("unknown format")
	}
	if o.limit < 1 || o.limit > 100 {
		return errors.New("limit must be 1..100")
	}
	fmt.Fprintln(os.Stdout)
	fmt.Fprintln(os.Stdout, install.Banner)
	fmt.Fprintln(os.Stdout)
	if *cookies != "" {
		o.Cookies = append(o.Cookies, "--cookies", *cookies)
	}
	if *browser != "" {
		o.Cookies = append(o.Cookies, "--cookies-from-browser", *browser)
	}
	var failures []error
	for _, target := range targets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := o.process(ctx, strings.TrimSpace(target)); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", target, err))
		}
	}
	fmt.Fprintln(os.Stdout)
	fmt.Fprintln(os.Stdout, install.Banner)
	fmt.Fprintln(os.Stdout)
	return errors.Join(failures...)
}
func (o options) process(ctx context.Context, target string) error {
	t := model.Track{Title: target, URL: youtube.URL(target)}
	video := o.format == "best" || o.format == "video"
	if t.URL != "" {
		args := append([]string{"--ignore-config", "--no-playlist", "--skip-download", "--print", "%(title)s"}, o.Cookies...)
		data, err := process.Run(ctx, "yt-dlp", append(args, "--", t.URL)...)
		if err != nil {
			return err
		}
		t.Title = strings.TrimSpace(string(data))
	} else {
		if spotify.ValidID(target) || strings.HasPrefix(target, "spotify:") || strings.Contains(target, "://") {
			kind, id, err := spotify.Resolve(ctx, target)
			if err != nil {
				return err
			}
			if kind != "track" {
				return errors.New("only a single track can be downloaded from the terminal; playlists are supported in the web UI (spotgrab serve)")
			}
			rows, err := spotify.Metadata(ctx, kind, id)
			if err != nil {
				return err
			}
			t = rows[0]
		}
		if !media.Valid(t) {
			return errors.New("invalid track")
		}
		matches, err := o.Search(ctx, t, o.limit, video)
		if err != nil {
			return err
		}
		if o.show {
			for i, c := range matches {
				fmt.Printf("%d. %.3f %s (%s, %ds) %s\n", i+1, c.Score, c.Title, c.Channel, c.Seconds, c.URL)
			}
		}
		variants := matches[:min(maxVariants, len(matches))]
		idx := 0
		if !o.dry && !o.best {
			if !o.show {
				fmt.Printf("Choose a YouTube variant for %s:\n", trackLabel(t))
				for i, c := range variants {
					fmt.Printf("  %d. %.3f %s (%s, %ds)\n     %s\n", i+1, c.Score, c.Title, c.Channel, c.Seconds, c.URL)
				}
			}
			for {
				fmt.Printf("Variant [1-%d], Enter = 1, q = cancel: ", len(variants))
				if !o.reader.Scan() {
					if err := o.reader.Err(); err != nil {
						return err
					}
					break // no input: keep the top match
				}
				answer := strings.ToLower(strings.TrimSpace(o.reader.Text()))
				if answer == "q" || answer == "quit" || answer == "exit" {
					fmt.Println("Cancelled.")
					return nil
				}
				if answer == "" {
					break
				}
				n, err := strconv.Atoi(answer)
				if err == nil && n >= 1 && n <= len(variants) {
					idx = n - 1
					break
				}
				fmt.Printf("Enter a number from 1 to %d, or q to cancel.\n", len(variants))
			}
		}
		t.URL = matches[idx].URL
	}
	fmt.Println(media.Filename(t), t.URL)
	if o.dry {
		return nil
	}
	ext := o.format
	if video {
		ext = "mp4"
	}
	out, err := filepath.Abs(o.out)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(out, 0755); err != nil {
		return err
	}
	dest := filepath.Join(out, media.Filename(t)+"."+ext)
	if !o.force {
		if _, err = os.Lstat(dest); err == nil {
			fmt.Println("Already exists:", dest)
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	dir, err := os.MkdirTemp(out, ".spotgrab-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path, err := o.Fetch(ctx, dir, t.URL, o.format, t, true)
	if err != nil {
		return err
	}
	if filepath.Ext(path) != "."+ext {
		return errors.New("unexpected output format")
	}
	if o.force {
		err = os.Rename(path, dest)
	} else {
		err = os.Link(path, dest)
	}
	if err == nil {
		fmt.Println("Saved:", dest)
	}
	return err
}

func trackLabel(t model.Track) string {
	if t.Artist != "" && t.Title != "" {
		return t.Artist + " - " + t.Title
	}
	if t.Title != "" {
		return t.Title
	}
	return t.Artist
}
