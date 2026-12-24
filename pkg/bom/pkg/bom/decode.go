package bom

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"

	"github.com/bitxeno/atvloadly/pkg/bom/pkg/helper"
	"github.com/bitxeno/atvloadly/pkg/bom/pkg/reader"
)

type BomParser interface {
	// parse bom headers
	Parse() error

	// read all block names
	BlockNames() []string

	// read named block
	ReadBlock(name string) (io.Reader, error)

	// read named tree block
	ReadTree(name string, entry func(k io.Reader, d io.Reader) error) error
}

type bom struct {
	r io.ReadSeeker

	header     *Header
	blockTable *BlockTable
	vars       []Var
}

var _ BomParser = (*bom)(nil)

var (
	// ErrBlockLengthZero = errors.New("block length is zero")
	ErrBlockNotFound = errors.New("block not found")
	ErrNameNotMatch  = errors.New("name not match")
	ErrTreeLoop      = errors.New("tree nodes refer to each other")
)

func New(r io.ReadSeeker) BomParser {
	return &bom{r: r}
}

func (b *bom) Parse() error {

	f := b.r

	header := &Header{}
	err := binary.Read(f, binary.BigEndian, header)
	if err != nil {
		log.Printf("read header error: %v", err)
		return err
	}
	if HeaderMagic != header.Magic.String() {
		err := fmt.Errorf("header magic not match header.Magic[8] = '%s'", header.Magic.String())
		log.Print(err)
		return err
	}
	b.header = header

	// blockTable
	if _, err := f.Seek(int64(b.header.IndexOffset), io.SeekStart); err != nil {
		return err
	}
	blockTable := &BlockTable{}
	// read table block length
	if err := binary.Read(f, binary.BigEndian, &blockTable.NumberOfBlockTablePointers); err != nil {
		return err
	}
	// read table block pointers
	for i := uint32(0); i < blockTable.NumberOfBlockTablePointers; i++ {
		p := &Pointer{}
		if err := binary.Read(f, binary.BigEndian, p); err != nil {
			return err
		}
		// First entry must always be a null entry
		if i == 0 && (p.Address != 0 || p.Length != 0) {
			return errors.New("first entry not be a null entry")
		}
		blockTable.BlockPointers = append(blockTable.BlockPointers, p)
	}
	b.blockTable = blockTable

	// read vars
	if _, err := f.Seek(int64(header.VarsOffset), io.SeekStart); err != nil {
		return err
	}
	vars := &Vars{}
	if err := binary.Read(f, binary.BigEndian, &vars.Count); err != nil {
		return err
	}
	for i := uint32(0); i < vars.Count; i++ {
		v := Var{}
		if err := binary.Read(f, binary.BigEndian, &v.Index); err != nil {
			return err
		}
		if err := binary.Read(f, binary.BigEndian, &v.Length); err != nil {
			return err
		}

		// parse name
		name, err := helper.ReadString(f, int(v.Length))
		if err != nil {
			log.Printf("read var name error: %v", err)
			return err
		}
		v.Name = name

		vars.List = append(vars.List, v)
	}
	b.vars = vars.List

	return nil
}

// Block: get block with name
func (b *bom) ReadBlock(name string) (io.Reader, error) {
	for _, v := range b.vars {

		if v.Name != name {
			continue
		}

		b, err := b.blockReader(v.Index)
		if err != nil {
			return nil, err
		}
		return b, nil
	}
	return nil, ErrNameNotMatch
}

func (b *bom) BlockNames() []string {
	names := make([]string, len(b.vars))
	for i, v := range b.vars {
		names[i] = v.Name
	}
	return names
}

func (b *bom) blockReader(index uint32) (io.Reader, error) {
	if index >= uint32(len(b.blockTable.BlockPointers)) {
		return nil, ErrBlockNotFound
	}
	p := b.blockTable.BlockPointers[index]
	return reader.New(b.r, int64(p.Address), int64(p.Length)), nil
}

// Block: get tree block with name
func (b *bom) ReadTree(name string, loop func(k io.Reader, d io.Reader) error) error {
	for _, v := range b.vars {

		if v.Name != name {
			continue
		}

		entryBuf, err := b.blockReader(v.Index)
		if err != nil {
			return err
		}
		entry := TreeEntry{}
		if err := binary.Read(entryBuf, binary.BigEndian, &entry); err != nil {
			return err
		}

		tree, buf, err := b.readTree(entry.Index)
		if err != nil {
			return err
		}
		// A valid tree reads every block at most once.
		nodes := 1
		for tree.IsLeaf == 0 {
			if nodes++; nodes > len(b.blockTable.BlockPointers) {
				return ErrTreeLoop
			}
			pi := TreeIndex{}
			if err := binary.Read(buf, binary.BigEndian, &pi); err != nil {
				return err
			}
			tree, buf, err = b.readTree(pi.ValueIndex)
			if err != nil {
				return err
			}
		}

		for {
			tree.List = make([]TreeIndex, tree.Count)
			for i := uint16(0); i < tree.Count; i++ {
				pi := TreeIndex{}
				if err := binary.Read(buf, binary.BigEndian, &pi); err != nil {
					return err
				}
				tree.List[i] = pi

				// get key and data
				kbuf, err := b.blockReader(pi.KeyIndex)
				if err != nil {
					// in case of BITMAPKEYS, i don't know why not found, temporary handle
					if err == ErrBlockNotFound {
						p := make([]byte, 4)
						binary.BigEndian.PutUint32(p, pi.KeyIndex)
						kbuf = bytes.NewBuffer(p)
					} else {
						return err
					}
				}
				vbuf, err := b.blockReader(pi.ValueIndex)
				if err != nil {
					return err
				}
				// loop callback entry
				if err := loop(kbuf, vbuf); err != nil {
					return err
				}
			}

			if tree.Forward == 0 {
				return nil
			}
			if nodes++; nodes > len(b.blockTable.BlockPointers) {
				return ErrTreeLoop
			}

			tree, buf, err = b.readTree(tree.Forward)
			if err != nil {
				return err
			}
		}
	}

	return ErrNameNotMatch
}

func (b *bom) readTree(index uint32) (*Tree, io.Reader, error) {
	buf, err := b.blockReader(index)
	if err != nil {
		return nil, nil, err
	}

	tree := &Tree{}
	for _, field := range []any{&tree.IsLeaf, &tree.Count, &tree.Forward, &tree.Backward} {
		if err := binary.Read(buf, binary.BigEndian, field); err != nil {
			return nil, nil, err
		}
	}
	return tree, buf, nil
}
