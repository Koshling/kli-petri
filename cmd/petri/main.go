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

func run() error {
	mode := flag.String("mode", "pretrain", "session mode: pretrain, finetune, inference")
	input := flag.String("input", "", "optional .json or .jsonl file")
	interval := flag.Duration("input-interval", 0, "optional delay between JSONL records (e.g. 1200ms)")
	flag.Parse()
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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := terminal.Open()
	if err != nil {
		return err
	}
	defer s.Close()
	var events <-chan app.Event
	ui := &pretrain.UI{}
	if *input != "" {
		ch := make(chan app.Event)
		events = ch
		ui.Source = filepath.Base(*input)
		go app.ReadSourcePaced(ctx, *input, ch, *interval)
	}
	return app.Run(ctx, app.Input{Keys: s.Keys, Events: events, Out: os.Stdout, Size: func() (app.Size, error) {
		w, h, err := s.Size()
		return app.Size{W: w, H: h}, err
	}}, ui)
}
