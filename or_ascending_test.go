package roaring

import (
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makeAscendingSingleContainerParts(n int, cow bool) []*Bitmap {
	parts := make([]*Bitmap, n)
	for i := range parts {
		hi := uint32(i) << 16
		bm := BitmapOf(hi, hi|7, hi|99, hi|1000, hi|40000)
		bm.SetCopyOnWrite(cow)
		parts[i] = bm
	}
	return parts
}

func BenchmarkOrAscendingSingleContainerPages(b *testing.B) {
	for _, n := range []int{100, 5000, 25000} {
		for _, cow := range []bool{false, true} {
			parts := makeAscendingSingleContainerParts(n, cow)
			b.Run(fmt.Sprintf("Or/n=%d/cow=%v", n, cow), func(b *testing.B) {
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

		parts := makeAscendingSingleContainerParts(n, false)
		b.Run(fmt.Sprintf("FastOr/n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				FastOr(parts...)
			}
		})
	}
}

func TestOrEdgeCasesAndOrderings(t *testing.T) {
	t.Run("disjoint ascending", func(t *testing.T) {
		rb := BitmapOf(1, 2, 1<<16|5)
		x2 := BitmapOf(2<<16|10, 5<<16|20)
		rb.Or(x2)
		assert.Equal(t, []uint32{1, 2, 1<<16 | 5, 2<<16 | 10, 5<<16 | 20}, rb.ToArray())
	})

	t.Run("overlapping keys and values", func(t *testing.T) {
		rb := BitmapOf(1, 1<<16|5, 3<<16|7)
		x2 := BitmapOf(1<<16|5, 1<<16|9, 2<<16|3, 3<<16|8, 4<<16|1)
		rb.Or(x2)
		assert.Equal(t, []uint32{1, 1<<16 | 5, 1<<16 | 9, 2<<16 | 3, 3<<16 | 7, 3<<16 | 8, 4<<16 | 1}, rb.ToArray())
	})

	t.Run("descending keys", func(t *testing.T) {
		rb := BitmapOf(10<<16|1, 20<<16|2)
		x2 := BitmapOf(1<<16|3, 5<<16|4)
		rb.Or(x2)
		assert.Equal(t, []uint32{1<<16 | 3, 5<<16 | 4, 10<<16 | 1, 20<<16 | 2}, rb.ToArray())
	})

	t.Run("empty receiver and empty source", func(t *testing.T) {
		empty := NewBitmap()
		nonEmpty := BitmapOf(7, 3<<16|9)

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

	t.Run("maxUint16 key boundary", func(t *testing.T) {
		maxKey := uint32(math.MaxUint16) << 16
		rb := BitmapOf(maxKey - 1)
		x2 := BitmapOf(maxKey, math.MaxUint32)
		rb.Or(x2)
		assert.Equal(t, []uint32{maxKey - 1, maxKey, math.MaxUint32}, rb.ToArray())

		// Receiver already at maxUint16 key; source has strictly smaller key.
		rb2 := BitmapOf(maxKey, math.MaxUint32)
		x3 := BitmapOf(0, maxKey-1)
		rb2.Or(x3)
		assert.Equal(t, []uint32{0, maxKey - 1, maxKey, math.MaxUint32}, rb2.ToArray())

		// Both at maxUint16 key.
		rb3 := BitmapOf(maxKey)
		x4 := BitmapOf(math.MaxUint32)
		rb3.Or(x4)
		assert.Equal(t, []uint32{maxKey, math.MaxUint32}, rb3.ToArray())
	})
	t.Run("self-aliasing Or", func(t *testing.T) {
		for _, cow := range []bool{false, true} {
			rb := BitmapOf(1, 2, 1<<16|5, 3<<16|9)
			rb.SetCopyOnWrite(cow)
			pre := rb.Clone()
			want := rb.ToArray()
			rb.Or(rb)
			assert.Equal(t, want, rb.ToArray())
			rb.Add(1<<16 | 77)
			assert.Equal(t, want, pre.ToArray(), "mutating rb after self-Or corrupted pre-Or clone")
		}
	})
}

// TestOrCopyOnWriteCombinations verifies CoW isolation across all 4 (rbCOW, x2COW)
// pairs, key orderings (including mergeBulk's interleaved tail path), and mutation
// orders. Snapshots use ToArray so no CoW flags are pre-set before the Or under test.
func TestOrCopyOnWriteCombinations(t *testing.T) {
	mk := func(keys ...uint32) *Bitmap {
		bm := NewBitmap()
		for _, k := range keys {
			switch k % 3 {
			case 0:
				bm.Add(k<<16 | 1)
				bm.Add(k<<16 | 100)
			case 1:
				for i := uint32(0); i < 10000; i += 2 {
					bm.Add(k<<16 | i)
				}
			case 2:
				bm.AddRange(uint64(k)<<16|10, uint64(k)<<16|5000)
			}
		}
		bm.RunOptimize()
		return bm
	}
	cases := []struct {
		name   string
		rb, x2 []uint32
	}{
		{"ascending", []uint32{0, 1, 2}, []uint32{10, 11, 12}},
		{"overlap", []uint32{0, 1, 2}, []uint32{1, 2, 3}},
		{"descending", []uint32{10, 11, 12}, []uint32{0, 1, 2}},
		{"interleaved_tail", []uint32{0, 3, 6}, []uint32{1, 3, 4, 7, 8, 9}},
	}
	for _, rbCOW := range []bool{false, true} {
		for _, x2COW := range []bool{false, true} {
			for _, rbFirst := range []bool{false, true} {
				for _, tc := range cases {
					t.Run(fmt.Sprintf("%s/rbCOW=%v/x2COW=%v/rbFirst=%v", tc.name, rbCOW, x2COW, rbFirst), func(t *testing.T) {
						rb, x2 := mk(tc.rb...), mk(tc.x2...)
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

						allKeys := make([]uint32, 0, len(tc.rb)+len(tc.x2))
						allKeys = append(allKeys, tc.rb...)
						allKeys = append(allKeys, tc.x2...)

						if rbFirst {
							x2Snap := x2.ToArray()
							for _, k := range allKeys {
								rb.Add(k<<16 | 3)
								rb.Remove(k<<16 | 10)
								rb.Remove(k<<16 | 1)
							}
							require.Equal(t, x2Snap, x2.ToArray(), "rb-first mutation leaked into x2")
							return
						}

						rbBefore := rb.ToArray()
						for _, k := range tc.x2 {
							x2.Add(k<<16 | 3)
							x2.Remove(k<<16 | 10)
							x2.Remove(k<<16 | 1)
							x2.Remove(k<<16 | 100)
						}
						require.Equal(t, rbBefore, rb.ToArray(), "x2 mutation leaked into rb")

						x2After := x2.ToArray()
						for _, k := range allKeys {
							rb.Add(k<<16 | 5)
							rb.Remove(k<<16 | 12)
						}
						require.Equal(t, x2After, x2.ToArray(), "rb mutation leaked into x2")

						// A CoW clone of rb must not see later rb mutations.
						c := rb.Clone()
						cBefore := c.ToArray()
						for _, k := range allKeys {
							rb.Add(k<<16 | 7)
						}
						require.Equal(t, cBefore, c.ToArray(), "rb mutation leaked into post-Or clone")
					})
				}
			}
		}
	}
}
