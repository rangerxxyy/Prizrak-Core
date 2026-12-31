package trie

import (
	"encoding/binary"
	"errors"
	"io"
)

func (ss *DomainSet) WriteBin(w io.Writer) (err error) {
	// version
	_, err = w.Write([]byte{1})
	if err != nil {
		return err
	}

	// leaves
	err = binary.Write(w, binary.BigEndian, int64(len(ss.leaves)))
	if err != nil {
		return err
	}
	for _, d := range ss.leaves {
		err = binary.Write(w, binary.BigEndian, d)
		if err != nil {
			return err
		}
	}

	// labelBitmap
	err = binary.Write(w, binary.BigEndian, int64(len(ss.labelBitmap)))
	if err != nil {
		return err
	}
	for _, d := range ss.labelBitmap {
		err = binary.Write(w, binary.BigEndian, d)
		if err != nil {
			return err
		}
	}

	// labels
	err = binary.Write(w, binary.BigEndian, int64(len(ss.labels)))
	if err != nil {
		return err
	}
	_, err = w.Write(ss.labels)
	if err != nil {
		return err
	}

	return nil
}

func ReadDomainSetBin(r io.Reader) (ds *DomainSet, err error) {
	// version
	version := make([]byte, 1)
	_, err = io.ReadFull(r, version)
	if err != nil {
		return nil, err
	}
	if version[0] != 1 {
		return nil, errors.New("version is invalid")
	}

	ds = &DomainSet{}
	var block [4096]byte
	var length int64

	// leaves
	err = binary.Read(r, binary.BigEndian, &length)
	if err != nil {
		return nil, err
	}
	if length < 1 {
		return nil, errors.New("length is invalid")
	}
	ds.leaves = make([]uint64, length)
	if err = readBitmapWords(r, ds.leaves, block[:]); err != nil {
		return nil, err
	}

	// labelBitmap
	err = binary.Read(r, binary.BigEndian, &length)
	if err != nil {
		return nil, err
	}
	if length < 1 {
		return nil, errors.New("length is invalid")
	}
	ds.labelBitmap = make([]uint64, length)
	if err = readBitmapWords(r, ds.labelBitmap, block[:]); err != nil {
		return nil, err
	}

	// labels
	err = binary.Read(r, binary.BigEndian, &length)
	if err != nil {
		return nil, err
	}
	if length < 1 {
		return nil, errors.New("length is invalid")
	}
	ds.labels = make([]byte, length)
	_, err = io.ReadFull(r, ds.labels)
	if err != nil {
		return nil, err
	}

	ds.init()
	return ds, nil
}

// Decode in bounded chunks so large rule sets do not require a second full bitmap.
func readBitmapWords(r io.Reader, dst []uint64, block []byte) error {
	for len(dst) > 0 {
		n := len(dst)
		if n > len(block)/8 {
			n = len(block) / 8
		}
		if _, err := io.ReadFull(r, block[:8*n]); err != nil {
			return err
		}
		for i := 0; i < n; i++ {
			dst[i] = binary.BigEndian.Uint64(block[i*8:])
		}
		dst = dst[n:]
	}
	return nil
}
