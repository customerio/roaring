package roaring64

import (
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makeAscendingParts64(n int, sameHigh32, cow bool) []*Bitmap {
	parts := make([]*Bitmap, n)
	for i := range parts {
		var hi uint64
		if sameHigh32 {
			hi = uint64(i) << 16
		} else {
			hi = uint64(i) << 32
		}
		bm := BitmapOf(hi, hi|7, hi|99, hi|1000, hi|40000)
		bm.SetCopyOnWrite(cow)
		parts[i] = bm
	}
	return parts
}

func BenchmarkOrAscendingSingleContainerPages64(b *testing.B) {
	for _, layout := range []struct {
		name       string
		sameHigh32 bool
	}{
		{"SameHigh32", true},
		{"DistinctHigh32", false},
	} {
		for _, n := range []int{100, 5000, 25000} {
			for _, cow := range []bool{false, true} {
				parts := makeAscendingParts64(n, layout.sameHigh32, cow)
				b.Run(fmt.Sprintf("%s/Or/n=%d/cow=%v", layout.name, n, cow), func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						union := NewBitmap()
						union.SetCopyOnWrite(cow)
						for _, part := range parts {
							union.Or(part)
						}
					}
				})
			}

			parts := makeAscendingParts64(n, layout.sameHigh32, false)
			b.Run(fmt.Sprintf("%s/FastOr/n=%d", layout.name, n), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					FastOr(parts...)
				}
			})
		}
	}
}

func TestOrEdgeCasesAndOrderings64(t *testing.T) {
	t.Run("disjoint ascending same high32", func(t *testing.T) {
		rb := BitmapOf(1, 1<<16|5)
		x2 := BitmapOf(2<<16|10, 5<<16|20)
		rb.Or(x2)
		assert.Equal(t, []uint64{1, 1<<16 | 5, 2<<16 | 10, 5<<16 | 20}, rb.ToArray())
	})

	t.Run("disjoint ascending distinct high32", func(t *testing.T) {
		rb := BitmapOf(1, 1<<32|5)
		x2 := BitmapOf(2<<32|10, 5<<32|20)
		rb.Or(x2)
		assert.Equal(t, []uint64{1, 1<<32 | 5, 2<<32 | 10, 5<<32 | 20}, rb.ToArray())
	})

	t.Run("overlapping and descending", func(t *testing.T) {
		rb := BitmapOf(2<<32|1, 5<<32|2)
		x2 := BitmapOf(1<<32|3, 2<<32|4, 3<<32|5, 6<<32|6)
		rb.Or(x2)
		assert.Equal(t, []uint64{1<<32 | 3, 2<<32 | 1, 2<<32 | 4, 3<<32 | 5, 5<<32 | 2, 6<<32 | 6}, rb.ToArray())
	})

	t.Run("empty receiver and empty source", func(t *testing.T) {
		empty := NewBitmap()
		nonEmpty := BitmapOf(7, 3<<32|9)

		rb := NewBitmap()
		rb.Or(nonEmpty)
		assert.True(t, rb.Equals(nonEmpty))

		rb2 := nonEmpty.Clone()
		rb2.Or(empty)
		assert.True(t, rb2.Equals(nonEmpty))

		rb3 := NewBitmap()
		rb3.Or(empty)
		assert.True(t, rb3.IsEmpty())
	})

	t.Run("maxUint32 high-key boundary", func(t *testing.T) {
		maxHigh := uint64(math.MaxUint32) << 32
		rb := BitmapOf(maxHigh - 1)
		x2 := BitmapOf(maxHigh, math.MaxUint64)
		rb.Or(x2)
		assert.Equal(t, []uint64{maxHigh - 1, maxHigh, math.MaxUint64}, rb.ToArray())

		rb2 := BitmapOf(maxHigh, math.MaxUint64)
		x3 := BitmapOf(0, maxHigh-1)
		rb2.Or(x3)
		assert.Equal(t, []uint64{0, maxHigh - 1, maxHigh, math.MaxUint64}, rb2.ToArray())

		rb3 := BitmapOf(maxHigh)
		x4 := BitmapOf(math.MaxUint64)
		rb3.Or(x4)
		assert.Equal(t, []uint64{maxHigh, math.MaxUint64}, rb3.ToArray())
	})
	t.Run("self-aliasing Or", func(t *testing.T) {
		for _, cow := range []bool{false, true} {
			rb := BitmapOf(1, 2, 1<<16|5, 1<<32|9)
			rb.SetCopyOnWrite(cow)
			pre := rb.Clone()
			want := rb.ToArray()
			rb.Or(rb)
			assert.Equal(t, want, rb.ToArray())
			rb.Add(1<<32 | 77)
			assert.Equal(t, want, pre.ToArray(), "mutating rb after self-Or corrupted pre-Or clone")
		}
	})
}

// TestOrCopyOnWriteCombinations64 verifies CoW isolation across all 4 (rbCOW, x2COW)
// pairs, both same-high32 and distinct-high32 layouts, pre-Or clones (covering #525),
// and both mutation orders. Snapshots use ToArray so no CoW flags are pre-set before Or.
func TestOrCopyOnWriteCombinations64(t *testing.T) {
	mk := func(shift uint, keys ...uint64) *Bitmap {
		bm := NewBitmap()
		for _, k := range keys {
			switch k % 3 {
			case 0:
				bm.Add(k<<shift | 1)
				bm.Add(k<<shift | 100)
			case 1:
				for i := uint64(0); i < 10000; i += 2 {
					bm.Add(k<<shift | i)
				}
			case 2:
				bm.AddRange(k<<shift|10, k<<shift|5000)
			}
		}
		bm.RunOptimize()
		return bm
	}
	cases := []struct {
		name   string
		shift  uint
		rb, x2 []uint64
	}{
		{"sameHigh32_ascending", 16, []uint64{0, 1, 2}, []uint64{10, 11, 12}},
		{"sameHigh32_overlap", 16, []uint64{0, 1, 2}, []uint64{1, 2, 3}},
		{"sameHigh32_interleaved_tail", 16, []uint64{0, 3, 6}, []uint64{1, 3, 4, 7, 8, 9}},
		{"distinctHigh32_ascending", 32, []uint64{0, 1, 2}, []uint64{10, 11, 12}},
		{"distinctHigh32_overlap", 32, []uint64{0, 1, 2}, []uint64{1, 2, 3}},
		{"distinctHigh32_descending", 32, []uint64{10, 11, 12}, []uint64{0, 1, 2}},
		{"distinctHigh32_interleaved_tail", 32, []uint64{0, 3, 6}, []uint64{1, 3, 4, 7, 8, 9}},
	}
	for _, rbCOW := range []bool{false, true} {
		for _, x2COW := range []bool{false, true} {
			for _, rbFirst := range []bool{false, true} {
				for _, tc := range cases {
					t.Run(fmt.Sprintf("%s/rbCOW=%v/x2COW=%v/rbFirst=%v", tc.name, rbCOW, x2COW, rbFirst), func(t *testing.T) {
						rb, x2 := mk(tc.shift, tc.rb...), mk(tc.shift, tc.x2...)
						rb.SetCopyOnWrite(rbCOW)
						x2.SetCopyOnWrite(x2COW)

						pre := rb.Clone()
						preBefore := pre.ToArray()
						defer func() {
							require.Equal(t, preBefore, pre.ToArray(), "leak into pre-Or clone of rb")
						}()

						want := BitmapOf(append(rb.ToArray(), x2.ToArray()...)...)
						x2Before := x2.ToArray()

						rb.Or(x2)
						require.Equal(t, want.ToArray(), rb.ToArray())
						require.Equal(t, x2Before, x2.ToArray())

						allKeys := make([]uint64, 0, len(tc.rb)+len(tc.x2))
						allKeys = append(allKeys, tc.rb...)
						allKeys = append(allKeys, tc.x2...)

						if rbFirst {
							x2Snap := x2.ToArray()
							for _, k := range allKeys {
								rb.Add(k<<tc.shift | 3)
								rb.Remove(k<<tc.shift | 10)
								rb.Remove(k<<tc.shift | 1)
							}
							require.Equal(t, x2Snap, x2.ToArray(), "rb-first mutation leaked into x2")
							return
						}

						rbBefore := rb.ToArray()
						for _, k := range tc.x2 {
							x2.Add(k<<tc.shift | 3)
							x2.Remove(k<<tc.shift | 10)
							x2.Remove(k<<tc.shift | 1)
							x2.Remove(k<<tc.shift | 100)
						}
						require.Equal(t, rbBefore, rb.ToArray(), "x2 mutation leaked into rb")

						x2After := x2.ToArray()
						for _, k := range allKeys {
							rb.Add(k<<tc.shift | 5)
							rb.Remove(k<<tc.shift | 12)
						}
						require.Equal(t, x2After, x2.ToArray(), "rb mutation leaked into x2")

						c := rb.Clone()
						cBefore := c.ToArray()
						for _, k := range allKeys {
							rb.Add(k<<tc.shift | 7)
						}
						require.Equal(t, cBefore, c.ToArray(), "rb mutation leaked into post-Or clone")
					})
				}
			}
		}
	}
}
