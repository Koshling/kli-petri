package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Koshling/kli-petri/internal/app"
	"github.com/Koshling/kli-petri/internal/terminal"
	"github.com/Koshling/kli-petri/internal/ui/pretrain"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (runErr error) {
	mode := flag.String("mode", "pretrain", "session mode: pretrain, finetune, inference")
	input := flag.String("input", "", "optional .json or .jsonl file")
	interval := flag.Duration("input-interval", 0, "optional delay between JSONL records (e.g. 1200ms)")
	follow := flag.Bool("follow", false, "follow JSONL additions (automatic for unpaced JSONL, use --follow=false to read once)")
	transition := flag.Duration("petri-transition", pretrain.DefaultPetriTransitionDuration, "duration of the full Petri transition (e.g. 900ms)")
	archive := flag.String("archive", "", "archive a completed JSONL journal to JSONL.GZ")
	completed := flag.Bool("completed", false, "confirm that the exporter has stopped writing the archived journal")
	flag.Parse()
	followSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "follow" {
			followSet = true
		}
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *archive != "" {
		if !*completed || *input != "" || *follow || *interval != 0 {
			return errors.New("archive requires --completed and cannot be combined with input options")
		}
		path, err := app.ArchiveCompleted(ctx, *archive)
		if err == nil {
			fmt.Println(path)
		}
		return err
	}
	if *completed {
		return errors.New("--completed requires --archive")
	}
	if *transition <= 0 {
		return errors.New("petri-transition must be positive")
	}
	live := followInput(*input, *interval, *follow, followSet)
	if live && (*interval != 0 || !strings.EqualFold(filepath.Ext(*input), ".jsonl")) {
		return errors.New("--follow requires a JSONL input and cannot be combined with --input-interval")
	}
	switch *mode {
	case "pretrain":
	case "finetune", "inference":
		return fmt.Errorf("mode %q is not implemented", *mode)
	default:
		return fmt.Errorf("unknown mode %q", *mode)
	}
	if *input != "" {
		ext := strings.ToLower(filepath.Ext(*input))
		if ext != ".json" && ext != ".jsonl" {
			return errors.New("input must be a .json or .jsonl file")
		}
	}
	if *interval < 0 || (*interval > 0 && !strings.EqualFold(filepath.Ext(*input), ".jsonl")) {
		return errors.New("input-interval must be nonnegative and requires a JSONL file when set")
	}
	s, err := terminal.Open()
	if err != nil {
		return err
	}
	var warningCount uint64
	var lastWarning error
	defer func() {
		runErr = errors.Join(runErr, s.Close())
		if warningCount > 0 {
			fmt.Fprintf(os.Stderr, "Skipped %d journal records (last: %v)\n", warningCount, lastWarning)
		}
	}()
	var events <-chan app.Event
	ui := &pretrain.UI{}
	ui.SetPetriTransitionDuration(*transition)
	if *input != "" {
		ch := make(chan app.Event)
		events = ch
		ui.Source = filepath.Base(*input)
		if live {
			go app.FollowSource(ctx, *input, ch)
		} else {
			go app.ReadSourcePaced(ctx, *input, ch, *interval)
		}
	}
	return app.Run(ctx, app.Input{Keys: s.Keys, InputError: s.InputError, Follow: live, Events: events, Out: os.Stdout, Warn: func(err error) { warningCount++; lastWarning = err }, Size: func() (app.Size, error) {
		w, h, err := s.Size()
		return app.Size{W: w, H: h}, err
	}}, ui)
}

func followInput(path string, interval time.Duration, follow, explicit bool) bool {
	if explicit {
		return follow
	}
	return interval == 0 && strings.EqualFold(filepath.Ext(path), ".jsonl")
}
