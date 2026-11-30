package primitive

import (
	"image"
	"math"
)

// computeColor picks the optimal solid color for the pixels covered by lines.
// It keeps the original integer arithmetic when no weights are given, so an
// unweighted run is bit-for-bit identical to the pre-weights behavior.
func computeColor(target, current *image.RGBA, lines []Scanline, alpha int) Color {
	var rsum, gsum, bsum, count int64
	a := 0x101 * 255 / alpha
	for _, line := range lines {
		i := target.PixOffset(line.X1, line.Y)
		for x := line.X1; x <= line.X2; x++ {
			tr := int(target.Pix[i])
			tg := int(target.Pix[i+1])
			tb := int(target.Pix[i+2])
			cr := int(current.Pix[i])
			cg := int(current.Pix[i+1])
			cb := int(current.Pix[i+2])
			i += 4
			rsum += int64((tr-cr)*a + cr*0x101)
			gsum += int64((tg-cg)*a + cg*0x101)
			bsum += int64((tb-cb)*a + cb*0x101)
			count++
		}
	}
	if count == 0 {
		return Color{}
	}
	r := clampInt(int(rsum/count)>>8, 0, 255)
	g := clampInt(int(gsum/count)>>8, 0, 255)
	b := clampInt(int(bsum/count)>>8, 0, 255)
	return Color{r, g, b, alpha}
}

// computeColorWeighted is the weighted counterpart of computeColor. Each
// pixel's contribution is multiplied by its weight, so zero-weight pixels can
// never influence the chosen color. It uses the same algebra as computeColor
// (same blend factor a, same >>8 rescaling and clamping), only with float64
// accumulators because weights are fractional.
func computeColorWeighted(target, current *image.RGBA, weights *Weights, lines []Scanline, alpha int) Color {
	if weights == nil {
		return computeColor(target, current, lines, alpha)
	}
	var rsum, gsum, bsum, count float64
	a := float64(0x101 * 255 / alpha)
	for _, line := range lines {
		i := target.PixOffset(line.X1, line.Y)
		for x := line.X1; x <= line.X2; x++ {
			w := weights.offset(i)
			if w == 0 {
				i += 4
				continue
			}
			tr := float64(target.Pix[i])
			tg := float64(target.Pix[i+1])
			tb := float64(target.Pix[i+2])
			cr := float64(current.Pix[i])
			cg := float64(current.Pix[i+1])
			cb := float64(current.Pix[i+2])
			i += 4
			rsum += w * ((tr-cr)*a + cr*0x101)
			gsum += w * ((tg-cg)*a + cg*0x101)
			bsum += w * ((tb-cb)*a + cb*0x101)
			count += w
		}
	}
	if count == 0 {
		// every covered pixel has zero weight: the shape changes nothing that
		// matters, so its color is irrelevant
		return Color{}
	}
	r := clampInt(int(rsum/count)>>8, 0, 255)
	g := clampInt(int(gsum/count)>>8, 0, 255)
	b := clampInt(int(bsum/count)>>8, 0, 255)
	return Color{r, g, b, alpha}
}

func copyLines(dst, src *image.RGBA, lines []Scanline) {
	for _, line := range lines {
		a := dst.PixOffset(line.X1, line.Y)
		b := a + (line.X2-line.X1+1)*4
		copy(dst.Pix[a:b], src.Pix[a:b])
	}
}

func drawLines(im *image.RGBA, c Color, lines []Scanline) {
	const m = 0xffff
	sr, sg, sb, sa := c.NRGBA().RGBA()
	for _, line := range lines {
		ma := line.Alpha
		a := (m - sa*ma/m) * 0x101
		i := im.PixOffset(line.X1, line.Y)
		for x := line.X1; x <= line.X2; x++ {
			dr := uint32(im.Pix[i+0])
			dg := uint32(im.Pix[i+1])
			db := uint32(im.Pix[i+2])
			da := uint32(im.Pix[i+3])
			im.Pix[i+0] = uint8((dr*a + sr*ma) / m >> 8)
			im.Pix[i+1] = uint8((dg*a + sg*ma) / m >> 8)
			im.Pix[i+2] = uint8((db*a + sb*ma) / m >> 8)
			im.Pix[i+3] = uint8((da*a + sa*ma) / m >> 8)
			i += 4
		}
	}
}

// differenceFull computes the original unweighted RMSE score with integer
// accumulation. It is unchanged so that models without weights keep their
// exact historical scores.
func differenceFull(a, b *image.RGBA) float64 {
	size := a.Bounds().Size()
	w, h := size.X, size.Y
	var total uint64
	for y := 0; y < h; y++ {
		i := a.PixOffset(0, y)
		for x := 0; x < w; x++ {
			ar := int(a.Pix[i])
			ag := int(a.Pix[i+1])
			ab := int(a.Pix[i+2])
			aa := int(a.Pix[i+3])
			br := int(b.Pix[i])
			bg := int(b.Pix[i+1])
			bb := int(b.Pix[i+2])
			ba := int(b.Pix[i+3])
			i += 4
			dr := ar - br
			dg := ag - bg
			db := ab - bb
			da := aa - ba
			total += uint64(dr*dr + dg*dg + db*db + da*da)
		}
	}
	return math.Sqrt(float64(total)/float64(w*h*4)) / 255
}

// differenceFullWeighted computes the weighted RMSE between two images:
//
//	sqrt( sum_pixel weight[p] * sum_channel (a-b)^2 /
//	      (4 * sum_pixel weight[p]) ) / 255
//
// With a nil weights argument it delegates to the original differenceFull.
func differenceFullWeighted(a, b *image.RGBA, weights *Weights) float64 {
	if weights == nil {
		return differenceFull(a, b)
	}
	size := a.Bounds().Size()
	w, h := size.X, size.Y
	var total float64
	for y := 0; y < h; y++ {
		i := a.PixOffset(0, y)
		for x := 0; x < w; x++ {
			weight := weights.offset(i)
			if weight != 0 {
				ar := float64(a.Pix[i])
				ag := float64(a.Pix[i+1])
				ab := float64(a.Pix[i+2])
				aa := float64(a.Pix[i+3])
				br := float64(b.Pix[i])
				bg := float64(b.Pix[i+1])
				bb := float64(b.Pix[i+2])
				ba := float64(b.Pix[i+3])
				dr := ar - br
				dg := ag - bg
				db := ab - bb
				da := aa - ba
				total += weight * (dr*dr + dg*dg + db*db + da*da)
			}
			i += 4
		}
	}
	return math.Sqrt(total/(4*weights.weight)) / 255
}

// differencePartial updates a full-image score after only the pixels touched
// by lines have changed. The original integer implementation is preserved for
// unweighted models.
func differencePartial(target, before, after *image.RGBA, score float64, lines []Scanline) float64 {
	size := target.Bounds().Size()
	w, h := size.X, size.Y
	total := uint64(math.Pow(score*255, 2) * float64(w*h*4))
	for _, line := range lines {
		i := target.PixOffset(line.X1, line.Y)
		for x := line.X1; x <= line.X2; x++ {
			tr := int(target.Pix[i])
			tg := int(target.Pix[i+1])
			tb := int(target.Pix[i+2])
			ta := int(target.Pix[i+3])
			br := int(before.Pix[i])
			bg := int(before.Pix[i+1])
			bb := int(before.Pix[i+2])
			ba := int(before.Pix[i+3])
			ar := int(after.Pix[i])
			ag := int(after.Pix[i+1])
			ab := int(after.Pix[i+2])
			aa := int(after.Pix[i+3])
			i += 4
			dr1 := tr - br
			dg1 := tg - bg
			db1 := tb - bb
			da1 := ta - ba
			dr2 := tr - ar
			dg2 := tg - ag
			db2 := tb - ab
			da2 := ta - aa
			total -= uint64(dr1*dr1 + dg1*dg1 + db1*db1 + da1*da1)
			total += uint64(dr2*dr2 + dg2*dg2 + db2*db2 + da2*da2)
		}
	}
	return math.Sqrt(float64(total)/float64(w*h*4)) / 255
}

// differencePartialWeighted is the weighted counterpart of differencePartial.
// It turns the previous full-image weighted score back into the exact weighted
// sum of squared errors used by differenceFullWeighted, swaps the
// before/after contributions of every touched pixel (scaled by each pixel's
// weight), and recomputes the RMSE with the same divisor. Recomputing the
// score from scratch therefore always gives the same number as this
// incremental update.
func differencePartialWeighted(target, before, after *image.RGBA, weights *Weights, score float64, lines []Scanline) float64 {
	if weights == nil {
		return differencePartial(target, before, after, score, lines)
	}
	total := score * 255
	total *= total * (4 * weights.weight)
	for _, line := range lines {
		i := target.PixOffset(line.X1, line.Y)
		for x := line.X1; x <= line.X2; x++ {
			weight := weights.offset(i)
			if weight != 0 {
				tr := float64(target.Pix[i])
				tg := float64(target.Pix[i+1])
				tb := float64(target.Pix[i+2])
				ta := float64(target.Pix[i+3])
				br := float64(before.Pix[i])
				bg := float64(before.Pix[i+1])
				bb := float64(before.Pix[i+2])
				ba := float64(before.Pix[i+3])
				ar := float64(after.Pix[i])
				ag := float64(after.Pix[i+1])
				ab := float64(after.Pix[i+2])
				aa := float64(after.Pix[i+3])
				dr1 := tr - br
				dg1 := tg - bg
				db1 := tb - bb
				da1 := ta - ba
				dr2 := tr - ar
				dg2 := tg - ag
				db2 := tb - ab
				da2 := ta - aa
				total += weight * (dr2*dr2 + dg2*dg2 + db2*db2 + da2*da2 -
					(dr1*dr1 + dg1*dg1 + db1*db1 + da1*da1))
			}
			i += 4
		}
	}
	// Reconstructing the sum of squared errors from the rounded RMSE float
	// can leave a tiny negative residual (a few ULPs) when the touched
	// pixels account for the whole error; clamp pure round-trip noise to
	// zero before taking the square root.
	if total < 0 && total > -1e-9*4*weights.weight {
		total = 0
	}
	return math.Sqrt(total/(4*weights.weight)) / 255
}
