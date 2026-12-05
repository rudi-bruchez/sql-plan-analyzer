//go:build ignore

// split-icons cuts the icon sprite of the query-plan fork into one PNG per
// icon, so that the page shows each one with an <img> (spec 9.4, 11.4). It
// ran once; its output is committed under web/public/icons.
//
// The positions of qp.css are in the 240 x 216 space of its background-size,
// while the PNG is 320 x 288, so every position and size is scaled by 4/3.
//
//	go run scripts/split-icons.go <qp.css> <qp_icons.png> <output folder>
package main

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

// cssSpace and pngSpace are the sprite widths in the two coordinate spaces.
const (
	cssSpace = 240
	opSize   = 24 // operator icon size in the CSS space
	ovSize   = 12 // overlay size in the CSS space
)

var rule = regexp.MustCompile(`\.qp-(icon-\w+|iconwarn|iconpar|iconbatch) \{ background-position: -(\d+)px -(\d+)px; \}`)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: split-icons <qp.css> <qp_icons.png> <output folder>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, "split-icons:", err)
		os.Exit(1)
	}
}

func run(cssPath, pngPath, out string) error {
	css, err := os.ReadFile(cssPath)
	if err != nil {
		return err
	}
	f, err := os.Open(pngPath)
	if err != nil {
		return err
	}
	defer f.Close()
	sprite, err := png.Decode(f)
	if err != nil {
		return err
	}
	scale := func(v int) int { return v * sprite.Bounds().Dx() / cssSpace }
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	n := 0
	for _, m := range rule.FindAllStringSubmatch(string(css), -1) {
		x, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[3])
		name, size := m[1], opSize
		switch name {
		case "iconwarn", "iconpar", "iconbatch":
			name, size = "overlay-"+name[len("icon"):], ovSize
		default:
			name = name[len("icon-"):]
		}
		r := image.Rect(0, 0, scale(size), scale(size))
		dst := image.NewNRGBA(r)
		draw.Draw(dst, r, sprite, image.Pt(scale(x), scale(y)), draw.Src)
		o, err := os.Create(filepath.Join(out, name+".png"))
		if err != nil {
			return err
		}
		if err := png.Encode(o, dst); err != nil {
			o.Close()
			return err
		}
		if err := o.Close(); err != nil {
			return err
		}
		n++
	}
	if n == 0 {
		return fmt.Errorf("no icon rule found in %s", cssPath)
	}
	fmt.Println(n, "icons written")
	return nil
}
