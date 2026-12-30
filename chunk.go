package memo

import (
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/kelindar/floats"
)

const (
	messageDims  = 512
	poolBlock    = 256
	maxSentences = 3
)

func cosine(a, b []float32) float64 {
	var dot, x, y float64
	for i, v := range a {
		u, w := float64(v), float64(b[i])
		dot += u * w
		x += u * u
		y += w * w
	}
	if x == 0 || y == 0 {
		return 0
	}
	return dot / math.Sqrt(x*y)
}

func normalize(v []float32) bool {
	var norm float64
	for _, x := range v {
		norm += float64(x) * float64(x)
	}
	if norm == 0 || math.IsInf(norm, 0) || math.IsNaN(norm) {
		return false
	}
	scale := 1 / math.Sqrt(norm)
	if scale > math.MaxFloat32 {
		return false
	}
	for i, x := range v {
		v[i] = x * float32(scale)
	}
	return true
}

// Quantize consecutive 256-dimensional blocks independently. Reconstruct
// the unit vector in place for partitioning and equal-weight parent pooling.
func quantize(v []float32) bool {
	for start := 0; start < len(v); start += poolBlock {
		block := v[start:min(start+poolBlock, len(v))]
		var peak float32
		for _, x := range block {
			peak = max(peak, x, -x)
		}
		if peak == 0 {
			continue
		}
		for j, x := range block {
			q := int8(math.Round(float64(x) * 127 / float64(peak)))
			block[j] = float32(q) * peak
		}
	}
	return normalize(v)
}

// Maximize total pairwise cosine minus 0.65 per within-chunk pair.
// Backtracking yields exclusive sentence ends in transcript order.
func boundaries(v [][]float32) []int {
	best := make([]float64, len(v)+1)
	start := make([]int, len(best))
	for i := range v {
		best[i+1], start[i+1] = best[i], i
		score := 0.
		for j := i - 1; j >= 0 && i-j < maxSentences; j-- {
			for k := j + 1; k <= i; k++ {
				score += cosine(v[j], v[k]) - 0.65
			}
			if best[j]+score > best[i+1] {
				best[i+1], start[i+1] = best[j]+score, j
			}
		}
	}
	var ends []int
	for end := len(v); end > 0; end = start[end] {
		ends = append(ends, end)
	}
	slices.Reverse(ends)
	return ends
}

type memory struct {
	vector []float32
	chunks []byte
}

func buildMemory(raw [][]float32) (memory, error) {
	width := min(len(raw[0]), messageDims)
	vectors := make([][]float32, len(raw))
	for i, x := range raw {
		vectors[i] = slices.Clone(x[:width])
		if !quantize(vectors[i]) {
			return memory{}, errors.New("memo: degenerate sentence embedding")
		}
	}
	ends := boundaries(vectors)
	padded := chunkWidth(width)
	stride := 1 + floats.SizeQ4(padded)
	m := memory{vector: make([]float32, width), chunks: make([]byte, len(ends)*stride)}
	sum := make([]float32, padded)
	start := 0
	for i, end := range ends {
		clear(sum)
		for _, v := range vectors[start:end] {
			for j, x := range v {
				sum[j] += x
			}
		}
		block := m.chunks[i*stride : (i+1)*stride]
		block[0] = byte(end - start)
		floats.NewQ4(sum, block[1:])
		if !quantize(sum[:width]) {
			return memory{}, errors.New("memo: degenerate chunk embedding")
		}
		for j, x := range sum[:width] {
			m.vector[j] += x
		}
		start = end
	}
	if !normalize(m.vector) {
		return memory{}, errors.New("memo: degenerate message embedding")
	}
	return m, nil
}

func chunkWidth(width int) int {
	return (min(width, messageDims) + floats.QBlockSize - 1) / floats.QBlockSize * floats.QBlockSize
}

// A chunk stores its sentence count followed by packed Q4 blocks.
// Text stays in the message and is split only when an excerpt is needed.
func bestChunk(data []byte, query []float32) (float64, int, int, error) {
	query = query[:min(len(query), messageDims)]
	width := chunkWidth(len(query))
	if width != len(query) {
		var padded [messageDims]float32
		copy(padded[:], query)
		query = padded[:width]
	}
	stride := 1 + floats.SizeQ4(width)
	if len(data) == 0 || len(data)%stride != 0 {
		return 0, 0, 0, errors.New("memo: invalid chunk length")
	}
	best, lo, hi, offset := -2., 0, 0, 0

	for len(data) > 0 {
		count := int(data[0])
		if count < 1 || count > maxSentences {
			return 0, 0, 0, errors.New("memo: invalid chunk")
		}
		packed := floats.NewQ4(width, data[1:stride])
		score := float64(packed.Cosine(query))
		if math.IsNaN(score) || math.IsInf(score, 0) {
			return 0, 0, 0, errors.New("memo: invalid chunk score")
		}
		if score > best {
			best, lo, hi = score, offset, offset+count
		}
		data = data[stride:]
		offset += count
	}
	return best, lo, hi, nil
}

func (h candidate) excerpt() string {
	parts := sentences(h.message.Text)
	if h.lo < 0 || h.hi > len(parts) || h.lo >= h.hi {
		return h.message.Text
	}
	return strings.Join(parts[h.lo:h.hi], " ")
}
