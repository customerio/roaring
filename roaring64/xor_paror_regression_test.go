package roaring64

import (
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParOr64HighKeyChunkBoundary(t *testing.T) {
	t.Run("repro_same_high32_single_worker", func(t *testing.T) {
		a := BitmapOf(0xfffa0001)
		b := BitmapOf(0xffff0001)
		got := ParOr(1, a, b)
		require.NoError(t, got.Validate())
		require.EqualValues(t, 2, got.GetCardinality())
		require.Equal(t, []uint64{0xfffa0001, 0xffff0001}, got.ToArray())
	})

	t.Run("same_high32_max_bucket_sweep", func(t *testing.T) {
		hi32 := uint64(math.MaxUint32) << 32
		for _, workers := range []int{1, 2, 3, 4} {
			for span := 2; span <= 20; span++ {
				lo := hi32 | uint64(math.MaxUint16-span+1)<<16 | 1
				hi := hi32 | uint64(math.MaxUint16)<<16 | 2
				got := ParOr(workers, BitmapOf(lo), BitmapOf(hi))
				require.NoError(t, got.Validate(), "workers=%d span=%d", workers, span)
				require.Equal(t, []uint64{lo, hi}, got.ToArray(), "workers=%d span=%d", workers, span)
			}
		}
	})

	t.Run("distinct_high32_near_maxUint32_sweep", func(t *testing.T) {
		for _, workers := range []int{1, 2, 3, 4, 8} {
			for span := uint64(2); span <= 40; span++ {
				loKey := (uint64(math.MaxUint32) - span + 1) << 32
				hiKey := uint64(math.MaxUint32) << 32
				lo := loKey | 1
				hi := hiKey | 2
				got := ParOr(workers, BitmapOf(lo), BitmapOf(hi))
				require.NoError(t, got.Validate(), "workers=%d span=%d", workers, span)
				require.Equal(t, []uint64{lo, hi}, got.ToArray(), "workers=%d span=%d", workers, span)
			}
		}
	})
}

func TestXor64DoesNotMutateOrAliasRightOperand(t *testing.T) {
	t.Run("interleaved_high32_keys_no_aliasing", func(t *testing.T) {
		for _, cow := range []bool{false, true} {
			t.Run(fmt.Sprintf("cow=%v", cow), func(t *testing.T) {
				left := BitmapOf(0, 2<<32|5)
				right := BitmapOf(1<<32|7, 3<<32|9)
				left.SetCopyOnWrite(cow)
				right.SetCopyOnWrite(cow)

				rightBefore := right.ToArray()
				want := Xor(BitmapOf(left.ToArray()...), BitmapOf(rightBefore...)).ToArray()

				left.Xor(right)
				require.NoError(t, left.Validate())
				require.NoError(t, right.Validate())
				require.Equal(t, want, left.ToArray())
				require.Equal(t, rightBefore, right.ToArray(), "left.Xor(right) mutated right")

				left.Add(1<<32 | 99)
				left.Add(3<<32 | 99)
				require.Equal(t, rightBefore, right.ToArray(), "mutating left after Xor leaked into right")

				leftAfter := left.ToArray()
				right.Add(1<<32 | 123)
				right.Add(3<<32 | 123)
				require.Equal(t, leftAfter, left.ToArray(), "mutating right after Xor leaked into left")
			})
		}
	})

	t.Run("same_high32_aligned_keys", func(t *testing.T) {
		left := BitmapOf(1)
		right := NewBitmap()
		for i := uint64(0); i < 10000; i += 2 {
			right.Add(i)
		}
		rightBefore := right.ToArray()
		want := Xor(BitmapOf(left.ToArray()...), BitmapOf(rightBefore...)).ToArray()

		left.Xor(right)
		require.Equal(t, want, left.ToArray())
		require.Equal(t, rightBefore, right.ToArray())

		left.Add(3)
		require.Equal(t, rightBefore, right.ToArray())
	})
}
