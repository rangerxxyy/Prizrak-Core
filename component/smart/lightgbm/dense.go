package lightgbm

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
)

// Only audited numeric ensembles use the fixed-capacity reader. All other
// files are handled by leaves, including future revisions of these models.
type denseNode struct {
	cut         float64
	left, right int16
	feature     uint8
}
type denseForest struct {
	compiled bool
	clock    bool
	roots    []int16
	nodes    []denseNode
	values   []float64
}

func denseIndex(i, root, base, count, leaves int) (int16, bool) {
	if i >= 0 {
		if i >= count || root > math.MaxInt16-i {
			return 0, false
		}
		return int16(root + i), true
	}
	if i < -leaves || i < math.MinInt16+base {
		return 0, false
	}
	return int16(i - base), true
}

func tryDense(path string) (*denseForest, *FeatureTransforms) {
	if os.Getenv("PRIZRAK_SMART_BACKEND") == "leaves" {
		return nil, nil
	}
	st, err := os.Stat(path)
	if err != nil || (st.Size() != 111143 && st.Size() != 112279) {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	switch fmt.Sprintf("%x", sha256.Sum256(raw)) {
	case "55bd5b50941e0cc9714714bbcca1e86b7d8a971aca030fefd0046400bdba18a9", "9ab65a79ee96807b66fec265dcd2f1b9388dad175d3fa77bbc5073c34797ac3e":
	default:
		return nil, nil
	}
	// Parse the transforms from the same verified snapshot, even during reload.
	text := string(raw)
	_, tail, _ := strings.Cut(text, "[transforms]")
	params, _, _ := strings.Cut(tail, "[/transforms]")
	tf, err := parseTransformsContent(strings.Clone(params))
	if err != nil || !tf.TransformsEnabled || !tf.IsCompatible() || tf.ValidateTransforms(MaxFeatureSize) != nil {
		return nil, nil
	}
	prepareDenseKeywords()
	m := &denseForest{roots: make([]int16, 0, 80), nodes: make([]denseNode, 0, 2400), values: make([]float64, 0, 2400)}
	if hasCompiledDense && os.Getenv("PRIZRAK_SMART_BACKEND") != "flat" {
		return &denseForest{compiled: true, clock: len(raw) == 112279}, tf
	}
	var root, base, count int
	for text != "" {
		line, rest, _ := strings.Cut(text, "\n")
		text = rest
		if line == "end of trees" {
			break
		}
		k, s, _ := strings.Cut(line, "=")
		switch k {
		case "Tree":
			root = len(m.nodes)
			base = len(m.values)
			m.roots = append(m.roots, int16(root))
		case "num_leaves":
			n, err := strconv.Atoi(s)
			if err != nil || n < 2 || n > cap(m.nodes)-root+1 || n > cap(m.values)-base {
				return nil, nil
			}
			count = n - 1
			m.nodes = m.nodes[:root+count]
		case "split_feature", "threshold", "left_child", "right_child", "leaf_value":
			j := root
			for s != "" {
				var v string
				v, s, _ = strings.Cut(s, " ")
				if v == "" {
					continue
				}
				if k == "leaf_value" || k == "threshold" {
					f, err := strconv.ParseFloat(v, 64)
					if err != nil {
						return nil, nil
					}
					if k == "leaf_value" {
						m.values = append(m.values, f)
						continue
					}
					m.nodes[j].cut = f
				} else {
					i, err := strconv.Atoi(v)
					if err != nil {
						return nil, nil
					}
					n := &m.nodes[j]
					if k == "split_feature" {
						if i < 0 || i >= 30 {
							return nil, nil
						}
						n.feature = uint8(i)
					} else {
						child, ok := denseIndex(i, root, base, count, count+1)
						if !ok {
							return nil, nil
						}
						if k == "left_child" {
							n.left = child
						} else {
							n.right = child
						}
					}
				}
				j++
			}
		}
	}
	return m, tf
}

func (m *denseForest) predict(tf *FeatureTransforms, x []float64) float64 {
	for _, t := range tf.Transforms {
		tf.applyTransformInPlace(x, t)
	}
	// Both models have missing_type=None. leaves treats NaN as zero.
	for i, v := range x {
		if math.IsNaN(v) {
			x[i] = 0
		}
	}
	if m.compiled {
		return scoreFrozenDense(x, m.clock)
	}
	var sum float64
	for _, i := range m.roots {
		for i >= 0 {
			n := m.nodes[i]
			i = n.left
			if x[n.feature] > n.cut {
				i = n.right
			}
		}
		sum += m.values[^i]
	}
	return sum
}

// Only service categories 100..104 affect deriveConnectionType.
// Candidate lists retain the global keyword priority even for overlaps.
var denseKeywords [1024][]int
var shortKeywords []int

func prefixIndex(s string) int { return (int(s[0])*31 + int(s[1])) & 1023 }

var prepareDenseKeywords = sync.OnceFunc(func() {
	prepareKeywords()
	for i, entry := range allDomainKeywords {
		if len(entry.keyword) < 2 {
			shortKeywords = append(shortKeywords, i)
			continue
		}
		h := prefixIndex(entry.keyword)
		denseKeywords[h] = append(denseKeywords[h], i)
	}
})

func (m *denseForest) address(host, ip string) int {
	if host == "" {
		if ip != "" {
			return extractIPFeature(ip)
		}
		return 0
	}
	var lower [255]byte
	if len(host) > len(lower) {
		return extractDomainTypeFeature(host)
	}
	numeric := true
	for i := 0; i < len(host); i++ {
		c := host[i]
		if c >= 128 || c == ':' || c == '[' {
			return extractDomainTypeFeature(host)
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if (c < '0' || c > '9') && c != '.' {
			numeric = false
		}
		lower[i] = c
	}
	if numeric {
		return extractDomainTypeFeature(host)
	}
	prepareDenseKeywords()
	best := len(allDomainKeywords)
	for _, j := range shortKeywords {
		if strings.Contains(string(lower[:len(host)]), allDomainKeywords[j].keyword) {
			best = j
			break
		}
	}
	for i := 0; i+1 < len(host); i++ {
		h := (int(lower[i])*31 + int(lower[i+1])) & 1023
		for _, j := range denseKeywords[h] {
			if j >= best {
				break
			}
			kw := allDomainKeywords[j].keyword
			if len(host)-i >= len(kw) && string(lower[i:i+len(kw)]) == kw {
				best = j
				break
			}
		}
	}
	if best < len(allDomainKeywords) {
		return allDomainKeywords[best].category
	}
	return 0
}
