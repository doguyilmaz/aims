package cli

import (
	"context"
	"errors"
	"testing"
)

func TestConfirmInit(t *testing.T) {
	cancelled := errors.New("cancelled")
	for _, tt := range []struct {
		name string
		yes  bool
		err  error
	}{
		{name: "accept", yes: true},
		{name: "decline"},
		{name: "cancel", err: cancelled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			started, err := confirmInit(context.Background(), "1.2.3", func(start *bool) error {
				if !*start {
					t.Error("setup was not selected by default")
				}
				*start = tt.yes
				return tt.err
			}, func(_ context.Context, got initOptions) error {
				called = true
				if want := defaultInit("1.2.3"); got != want {
					t.Errorf("init options = %+v, want %+v", got, want)
				}
				return nil
			})
			if started != tt.yes || called != tt.yes || !errors.Is(err, tt.err) {
				t.Fatalf("started = %v, initialized = %v, error = %v", started, called, err)
			}
		})
	}
}
