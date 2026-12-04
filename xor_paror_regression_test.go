package roaring

import (
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestXorDoesNotMutateOrAliasRightOperand(t *testing.T) {
	makeContainer := func(kind string, seed uint32) *Bitmap {
		bm := NewBitmap()
		switch kind {
		case "array":
			bm.Add(1 + seed)
			bm.Add(100 + seed)
		case "bitmap":
			for i := uint32(0); i < 10000; i += 2 {
				bm.Add(i + seed)
			}
		case "run":
			bm.AddRange(uint64(10+seed), uint64(5000+seed))
			bm.RunOptimize()
		default:
			t.Fatalf("unknown kind %q", kind)
		}
		return bm
	}

	// Exact regression repro: {1} XOR 5,000 even values.
	t.Run("repro_array_xor_bitmap", func(t *testing.T) {
		left := BitmapOf(1)
		right := NewBitmap()
		for i := uint32(0); i < 10000; i += 2 {
			right.Add(i)
		}
		rightBefore := right.ToArray()
		want := Xor(left, right).ToArray()

		left.Xor(right)
		require.Equal(t, want, left.ToArray())
		require.Equal(t, rightBefore, right.ToArray(), "left.Xor(right) mutated right")

		left.Add(3)
		left.Remove(0)
		require.Equal(t, rightBefore, right.ToArray(), "mutating left after Xor leaked into right")
	})

	// Exercise mergeBulk (s1 > s2 before aligned array/run XOR bitmap containers).
	t.Run("mergeBulk_aligned_xor_bitmap", func(t *testing.T) {
		left := NewBitmap()
		left.Add(2<<16 | 1)
		left.AddRange(3<<16|10, 3<<16|5000)
		left.RunOptimize()

		right := NewBitmap()
		right.Add(1<<16 | 7)
		for i := uint32(0); i < 10000; i += 2 {
			right.Add(2<<16 | i)
			right.Add(3<<16 | i)
		}
		rightBefore := right.ToArray()
		want := Xor(BitmapOf(left.ToArray()...), BitmapOf(rightBefore...)).ToArray()

		left.Xor(right)
		require.NoError(t, left.Validate())
		require.Equal(t, want, left.ToArray())
		require.Equal(t, rightBefore, right.ToArray(), "mergeBulk Xor mutated right")

		left.Add(2<<16 | 3)
		left.Add(3<<16 | 3)
		require.Equal(t, rightBefore, right.ToArray(), "mutating left after mergeBulk Xor leaked into right")
	})

	kinds := []string{"array", "bitmap", "run"}
	for _, lk := range kinds {
		for _, rk := range kinds {
			for _, cow := range []bool{false, true} {
				name := fmt.Sprintf("%s_xor_%s/cow=%v", lk, rk, cow)
				t.Run(name, func(t *testing.T) {
					left := makeContainer(lk, 0)
					right := makeContainer(rk, 1)
					left.SetCopyOnWrite(cow)
					right.SetCopyOnWrite(cow)

					leftPre := left.Clone()
					leftPreArr := leftPre.ToArray()
					rightBefore := right.ToArray()
					want := Xor(BitmapOf(left.ToArray()...), BitmapOf(rightBefore...)).ToArray()

					left.Xor(right)
					require.NoError(t, left.Validate())
					require.NoError(t, right.Validate())
					require.Equal(t, want, left.ToArray())
					require.Equal(t, rightBefore, right.ToArray(), "left.Xor(right) mutated right")
					require.Equal(t, leftPreArr, leftPre.ToArray(), "left.Xor(right) mutated pre-Xor clone of left")

					// Mutate left and confirm right is unaffected.
					left.Add(65001)
					left.Remove(2)
					require.Equal(t, rightBefore, right.ToArray(), "mutating left after Xor leaked into right")

					// Mutate right and confirm left is unaffected.
					leftAfter := left.ToArray()
					right.Add(65003)
					right.Remove(1)
					require.Equal(t, leftAfter, left.ToArray(), "mutating right after Xor leaked into left")
				})
			}
		}
	}
}

func TestParOrHighKeyChunkBoundary(t *testing.T) {
	t.Run("repro_single_worker_high_keys", func(t *testing.T) {
		a := BitmapOf(0xfffa0001)
		b := BitmapOf(0xffff0001)
		got := ParOr(1, a, b)
		require.NoError(t, got.Validate())
		require.EqualValues(t, 2, got.GetCardinality())
		require.Equal(t, []uint32{0xfffa0001, 0xffff0001}, got.ToArray())
	})

	for _, workers := range []int{1, 2, 3, 4, 8} {
		for span := 2; span <= 40; span++ {
			loKey := uint32(math.MaxUint16 - span + 1)
			hiKey := uint32(math.MaxUint16)
			a := BitmapOf(loKey<<16 | 1)
			b := BitmapOf(hiKey<<16 | 2)
			got := ParOr(workers, a, b)
			require.NoError(t, got.Validate(), "workers=%d span=%d", workers, span)
			require.Equal(t, []uint32{loKey<<16 | 1, hiKey<<16 | 2}, got.ToArray(), "workers=%d span=%d", workers, span)
		}
	}
}
