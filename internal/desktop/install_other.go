//go:build !darwin

package desktop

import (
	"context"
	"fmt"
	"io"
)

func Install(context.Context, string, string, bool, io.Writer, io.Writer) error {
	return fmt.Errorf("Aims Usage requires macOS")
}
func Open(context.Context) error     { return fmt.Errorf("Aims Usage requires macOS") }
func LinkCLI(string) (string, error) { return "", fmt.Errorf("Aims Usage requires macOS") }

func binaryPlistXML([]byte) ([]byte, error) {
	return nil, fmt.Errorf("binary app metadata requires macOS")
}

func Outdated(string) (Status, bool) { return Status{}, false }

// Replaced describes an update: the version replaced and where its copy went.
type Replaced struct {
	Version string
	Kept    string
}

func Update(context.Context, string, io.Writer) (Replaced, error) { return Replaced{}, nil }
