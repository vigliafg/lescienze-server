// Package innoextract locates and runs the bundled innoextract tool.
package innoextract

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Name returns the executable name for the current platform.
func Name() string {
	if runtime.GOOS == "windows" {
		return "innoextract.exe"
	}
	return "innoextract"
}

// Find returns the path of innoextract: first next to the running program,
// then in PATH.
func Find(explicit string) (string, error) {
	candidates := []string{}
	if explicit != "" {
		candidates = append(candidates, explicit)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), Name()))
	}
	if p, err := exec.LookPath(Name()); err == nil {
		candidates = append(candidates, p)
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("innoextract non trovato: metti %s accanto a prepara-archivio o installalo nel PATH", Name())
}

// Extract unpacks an Inno Setup installer into outDir.
func Extract(bin, setup, outDir string) error {
	cmd := exec.Command(bin, "-s", "-d", outDir, setup)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("innoextract: %w\n%s", err, buf.String())
	}
	return nil
}
