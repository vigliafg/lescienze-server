// Command crea-manifest builds the public PDF manifest from the two original
// DVD images. It is an internal build tool, not shipped in the public repo.
package main

import (
	"crypto/md5"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"lescienze/internal/media"
)

type item struct {
	name string
	open func() (io.ReadSeekCloser, error)
}

func main() {
	out := flag.String("out", "manifest", "cartella di uscita")
	flag.Parse()
	args := flag.Args()
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "uso: crea-manifest [-out DIR] LESCIENZE1.iso LESCIENZE2.iso")
		os.Exit(1)
	}
	items := map[string]item{}
	for _, src := range args {
		iso, err := media.OpenISO(src)
		if err != nil {
			fmt.Fprintf(os.Stderr, "errore: %v\n", err)
			os.Exit(1)
		}
		for _, p := range iso.Paths() {
			low := strings.ToLower(strings.TrimPrefix(p, "/"))
			if !strings.HasPrefix(low, "articoli/") || !strings.HasSuffix(low, ".pdf") {
				continue
			}
			name := strings.ToLower(path.Base(p))
			if _, ok := items[name]; ok {
				continue
			}
			p := p
			items[name] = item{name: name, open: func() (io.ReadSeekCloser, error) {
				r, _, err := iso.Open(p)
				return r, err
			}}
		}
	}
	names := make([]string, 0, len(items))
	for n := range items {
		names = append(names, n)
	}
	sort.Strings(names)
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	list, err := os.Create(filepath.Join(*out, "pdf-attesi.txt"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer list.Close()
	sums, err := os.Create(filepath.Join(*out, "MD5SUMS-PDF"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer sums.Close()
	for i, name := range names {
		r, err := items[name].open()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
			os.Exit(1)
		}
		h := md5.New()
		_, err = io.Copy(h, r)
		r.Close()
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
			os.Exit(1)
		}
		fmt.Fprintln(list, name)
		fmt.Fprintf(sums, "%s  %s\n", hex.EncodeToString(h.Sum(nil)), name)
		if (i+1)%500 == 0 {
			fmt.Printf("  %d/%d\n", i+1, len(names))
		}
	}
	fmt.Printf("%d PDF in %s\n", len(names), *out)
}
