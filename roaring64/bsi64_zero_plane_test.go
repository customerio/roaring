package roaring64

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBSIZeroPlaneGrowth(t *testing.T) {
	t.Run("zero_value_SetValue_positive_then_negative_then_grow", func(t *testing.T) {
		var b BSI
		b.SetValue(1, 5)
		b.SetValue(2, -3)
		b.SetValue(3, 1000)

		v, ok := b.GetValue(1)
		require.True(t, ok)
		require.Equal(t, int64(5), v)

		v, ok = b.GetValue(2)
		require.True(t, ok)
		require.Equal(t, int64(-3), v)

		v, ok = b.GetValue(3)
		require.True(t, ok)
		require.Equal(t, int64(1000), v)
	})

	t.Run("zero_value_SetValue_negative_first_then_grow", func(t *testing.T) {
		var b BSI
		b.SetValue(1, -5)
		b.SetValue(2, 0)
		b.SetValue(3, 1000)
		b.SetValue(4, -1000)

		for col, want := range map[uint64]int64{1: -5, 2: 0, 3: 1000, 4: -1000} {
			got, ok := b.GetValue(col)
			require.True(t, ok, "col=%d", col)
			require.Equal(t, want, got, "col=%d", col)
		}
	})

	t.Run("zero_value_SetMany_signed_and_grow", func(t *testing.T) {
		var b BSI
		b.SetMany(BitmapOf(1, 2, 3), -7)
		b.SetMany(BitmapOf(4, 5), 1024)

		for _, col := range []uint64{1, 2, 3} {
			got, ok := b.GetValue(col)
			require.True(t, ok)
			require.Equal(t, int64(-7), got)
		}
		for _, col := range []uint64{4, 5} {
			got, ok := b.GetValue(col)
			require.True(t, ok)
			require.Equal(t, int64(1024), got)
		}
	})

	t.Run("zero_value_SetBigMany_positive_and_negative", func(t *testing.T) {
		var b BSI
		negBig := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 70))
		posBig := new(big.Int).Lsh(big.NewInt(1), 80)

		b.SetBigMany(BitmapOf(10, 20), negBig)
		b.SetBigMany(BitmapOf(30, 40), posBig)

		for _, col := range []uint64{10, 20} {
			got, ok := b.GetBigValue(col)
			require.True(t, ok)
			require.Equal(t, 0, negBig.Cmp(got), "want %s got %s", negBig, got)
		}
		for _, col := range []uint64{30, 40} {
			got, ok := b.GetBigValue(col)
			require.True(t, ok)
			require.Equal(t, 0, posBig.Cmp(got), "want %s got %s", posBig, got)
		}
	})

	t.Run("ReadFrom_empty_existence_bitmap_only_then_SetValue_and_SetMany", func(t *testing.T) {
		var buf bytes.Buffer
		_, err := NewBitmap().WriteTo(&buf)
		require.NoError(t, err)

		b := NewDefaultBSI()
		_, err = b.ReadFrom(bytes.NewReader(buf.Bytes()))
		require.NoError(t, err)
		require.Empty(t, b.bA)

		b.SetValue(1, 5)
		b.SetValue(2, -12)
		b.SetMany(BitmapOf(3, 4), 250)

		for col, want := range map[uint64]int64{1: 5, 2: -12, 3: 250, 4: 250} {
			got, ok := b.GetValue(col)
			require.True(t, ok, "col=%d", col)
			require.Equal(t, want, got, "col=%d", col)
		}

		// Also exercise SetMany directly on a zero-plane deserialized BSI.
		b2 := NewDefaultBSI()
		_, err = b2.ReadFrom(bytes.NewReader(buf.Bytes()))
		require.NoError(t, err)
		require.Empty(t, b2.bA)

		b2.SetMany(BitmapOf(7, 8), -42)
		b2.SetMany(BitmapOf(9), 500)
		for col, want := range map[uint64]int64{7: -42, 8: -42, 9: 500} {
			got, ok := b2.GetValue(col)
			require.True(t, ok, "col=%d", col)
			require.Equal(t, want, got, "col=%d", col)
		}
	})
}
