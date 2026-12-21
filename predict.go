package tiff

import (
	"encoding/binary"
	"fmt"
	"math"
)

// undoPredictor 原地撤销差分编码。buf 含 rows 行，每行 rowSamples 个样本，
// 样本按 TIFF 文件字节序（order）存放；只处理前 rows*rowBytes 字节，尾部多余
// 字节保持不变。stride 是同一通道水平相邻样本之间的样本数：chunky 为
// SamplesPerPixel，planar 为 1。不支持的预测器或样本宽度返回 ErrUnsupported，
// 缓冲区不够返回 ErrCorrupt。
//
// undoPredictor reverses difference coding in place on buf, which holds rows
// rows of rowSamples samples in TIFF file byte order (order). stride is the
// number of samples between horizontally adjacent samples of the same
// channel: SamplesPerPixel for chunky data, 1 for planar data. The first
// rows*rowBytes bytes of buf are transformed; any trailing bytes are left
// untouched. Unsupported predictor, sample width or short buffers report
// ErrUnsupported or ErrCorrupt.
func undoPredictor(buf []byte, rows, rowSamples, stride, bitsPerSample int, predictor Predictor, order Order) error {
	return runPredictor(buf, rows, rowSamples, stride, bitsPerSample, predictor, order, false)
}

// applyPredictor 是 undoPredictor 的逆操作：按给定预测器原地对 buf 做差分编码。
// 缓冲区布局与错误语义同 undoPredictor。
//
// applyPredictor is the inverse of undoPredictor: it difference-encodes buf in
// place for storage with the given predictor. See undoPredictor for the buffer
// layout and error reporting.
func applyPredictor(buf []byte, rows, rowSamples, stride, bitsPerSample int, predictor Predictor, order Order) error {
	return runPredictor(buf, rows, rowSamples, stride, bitsPerSample, predictor, order, true)
}

func runPredictor(buf []byte, rows, rowSamples, stride, bitsPerSample int, predictor Predictor, order Order, encode bool) error {
	switch predictor {
	case 0, PredictorNone:
		return nil
	case PredictorHorizontal:
		switch bitsPerSample {
		case 8, 16, 32, 64:
		default:
			return fmt.Errorf("%w: horizontal predictor with %d bits per sample", ErrUnsupported, bitsPerSample)
		}
		rowBytes, err := checkPredictorBuf(buf, rows, rowSamples, stride, bitsPerSample/8)
		if err != nil || rowBytes == 0 {
			return err
		}
		bo := order.byteOrder()
		for r := 0; r < rows; r++ {
			row := buf[r*rowBytes : (r+1)*rowBytes]
			predictHorizontalRow(row, rowSamples, stride, bitsPerSample, bo, encode)
		}
		return nil
	case PredictorFloat:
		if bitsPerSample != 32 && bitsPerSample != 64 {
			return fmt.Errorf("%w: floating-point predictor with %d bits per sample", ErrUnsupported, bitsPerSample)
		}
		rowBytes, err := checkPredictorBuf(buf, rows, rowSamples, stride, bitsPerSample/8)
		if err != nil || rowBytes == 0 {
			return err
		}
		return predictFloat(buf, rowBytes, rows, rowSamples, stride, bitsPerSample, order, encode)
	}
	return fmt.Errorf("%w: predictor %d", ErrUnsupported, uint16(predictor))
}

// checkPredictorBuf 校验预测器几何参数与 buf 长度，返回每行字节数。
// 返回 0 行字节且 err 为 nil 表示没有数据需要处理。
//
// checkPredictorBuf validates the predictor geometry against buf and returns
// the number of bytes per row. A zero rowBytes with a nil error means there is
// nothing to transform.
func checkPredictorBuf(buf []byte, rows, rowSamples, stride, bytesPerSample int) (rowBytes int, err error) {
	if rows < 0 || rowSamples < 0 {
		return 0, fmt.Errorf("%w: negative predictor dimensions %dx%d", ErrCorrupt, rows, rowSamples)
	}
	if rows == 0 || rowSamples == 0 {
		return 0, nil
	}
	if stride <= 0 {
		return 0, fmt.Errorf("%w: invalid predictor stride %d", ErrCorrupt, stride)
	}
	if rowSamples > math.MaxInt/bytesPerSample {
		return 0, fmt.Errorf("%w: predictor row too large", ErrCorrupt)
	}
	rowBytes = rowSamples * bytesPerSample
	if rows > math.MaxInt/rowBytes || len(buf) < rows*rowBytes {
		return 0, fmt.Errorf("%w: predictor buffer has %d bytes, need %d rows of %d", ErrCorrupt, len(buf), rows, rowBytes)
	}
	return rowBytes, nil
}

// predictHorizontalRow 对一行施加或撤销预测器 2。样本按文件字节序解读，
// 所以模 2^bits 的加减与宿主字节序无关。
//
// predictHorizontalRow applies or reverses Predictor 2 on one row. Samples
// are interpreted in file byte order so the modular arithmetic is independent
// of the host.
func predictHorizontalRow(row []byte, rowSamples, stride, bitsPerSample int, bo binary.ByteOrder, encode bool) {
	if encode {
		for i := rowSamples - 1; i >= stride; i-- {
			switch bitsPerSample {
			case 8:
				row[i] -= row[i-stride]
			case 16:
				p, q := i*2, (i-stride)*2
				bo.PutUint16(row[p:], bo.Uint16(row[p:])-bo.Uint16(row[q:]))
			case 32:
				p, q := i*4, (i-stride)*4
				bo.PutUint32(row[p:], bo.Uint32(row[p:])-bo.Uint32(row[q:]))
			case 64:
				p, q := i*8, (i-stride)*8
				bo.PutUint64(row[p:], bo.Uint64(row[p:])-bo.Uint64(row[q:]))
			}
		}
		return
	}
	for i := stride; i < rowSamples; i++ {
		switch bitsPerSample {
		case 8:
			row[i] += row[i-stride]
		case 16:
			p, q := i*2, (i-stride)*2
			bo.PutUint16(row[p:], bo.Uint16(row[p:])+bo.Uint16(row[q:]))
		case 32:
			p, q := i*4, (i-stride)*4
			bo.PutUint32(row[p:], bo.Uint32(row[p:])+bo.Uint32(row[q:]))
		case 64:
			p, q := i*8, (i-stride)*8
			bo.PutUint64(row[p:], bo.Uint64(row[p:])+bo.Uint64(row[q:]))
		}
	}
}

// predictFloat 对 buf 施加或撤销预测器 3（Adobe Photoshop TIFF Technical
// Note 3），布局与 libtiff 的 fpDiff/fpAcc 一致。
//
// 编码时先把每行交错的样本拆成 bitsPerSample/8 个字节平面，每平面 rowSamples
// 字节，最高字节平面在前（逻辑上是大端字节，小端文件按样本反转字节），然后以
// 样本步长 stride 对整行平面字节做水平差分。差分不按平面断开，所以第一个平面
// 之后的前 stride 个字节会跨平面取前一个平面的末尾；存进文件的平面字节因此与
// 文件字节序无关。
//
// 解码时先累加还原平面，再把各平面散回按文件字节序交错存放的样本。
//
// predictFloat applies or reverses Predictor 3 (Adobe Photoshop TIFF Technical
// Note 3) on buf, following libtiff's fpDiff/fpAcc layout. Encoding gathers
// each row of interleaved samples into bitsPerSample/8 byte planes of
// rowSamples bytes, most significant plane first (big-endian logical bytes,
// byte-reversed per sample for little-endian files), then horizontally
// differences the whole planar row with sample step stride; the row of
// planar bytes is stored as is, which makes the encoded rows identical for
// both file byte orders. The difference runs flat across the row, so the
// first stride bytes of each plane after the first are differenced against
// the last bytes of the preceding plane.
//
// Decoding accumulates the planar row, then scatters the planes back into
// interleaved samples in file byte order.
func predictFloat(buf []byte, rowBytes, rows, rowSamples, stride, bitsPerSample int, order Order, encode bool) error {
	bps := bitsPerSample / 8
	le := order != BigEndian
	plane := make([]byte, rowBytes)
	for r := 0; r < rows; r++ {
		row := buf[r*rowBytes : (r+1)*rowBytes]
		if encode {
			for s := 0; s < rowSamples; s++ {
				sample := row[s*bps : s*bps+bps]
				for b := 0; b < bps; b++ {
					j := b
					if le {
						j = bps - 1 - b
					}
					plane[b*rowSamples+s] = sample[j]
				}
			}
			for i := rowBytes - 1; i >= stride; i-- {
				plane[i] -= plane[i-stride]
			}
			copy(row, plane)
			continue
		}
		copy(plane, row)
		for i := stride; i < rowBytes; i++ {
			plane[i] += plane[i-stride]
		}
		for s := 0; s < rowSamples; s++ {
			sample := row[s*bps : s*bps+bps]
			for b := 0; b < bps; b++ {
				j := b
				if le {
					j = bps - 1 - b
				}
				sample[j] = plane[b*rowSamples+s]
			}
		}
	}
	return nil
}
