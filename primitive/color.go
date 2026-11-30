package primitive

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
)

type Color struct {
	R, G, B, A int
}

func MakeColor(c color.Color) Color {
	r, g, b, a := c.RGBA()
	return Color{int(r / 257), int(g / 257), int(b / 257), int(a / 257)}
}

func MakeHexColor(x string) Color {
	x = strings.Trim(x, "#")
	var r, g, b, a int
	a = 255
	switch len(x) {
	case 3:
		fmt.Sscanf(x, "%1x%1x%1x", &r, &g, &b)
		r = (r << 4) | r
		g = (g << 4) | g
		b = (b << 4) | b
	case 4:
		fmt.Sscanf(x, "%1x%1x%1x%1x", &r, &g, &b, &a)
		r = (r << 4) | r
		g = (g << 4) | g
		b = (b << 4) | b
		a = (a << 4) | a
	case 6:
		fmt.Sscanf(x, "%02x%02x%02x", &r, &g, &b)
	case 8:
		fmt.Sscanf(x, "%02x%02x%02x%02x", &r, &g, &b, &a)
	}
	return Color{r, g, b, a}
}

func (c *Color) NRGBA() color.NRGBA {
	return color.NRGBA{uint8(c.R), uint8(c.G), uint8(c.B), uint8(c.A)}
}

// ParsePalette parses a comma-separated list of hex colors (e.g.
// "ff0000, 00ff00, #0000ff") into a fixed palette. It returns an error
// if any entry is not valid hex or if the list contains no colors.
func ParsePalette(s string) ([]Color, error) {
	var result []Color
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		hex := strings.TrimPrefix(part, "#")
		switch len(hex) {
		case 3, 4, 6, 8:
		default:
			return nil, fmt.Errorf("invalid palette color: %q", part)
		}
		if _, err := strconv.ParseUint(hex, 16, 32); err != nil {
			return nil, fmt.Errorf("invalid palette color: %q", part)
		}
		result = append(result, MakeHexColor(part))
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("palette must contain at least one color")
	}
	return result, nil
}
