// Command meld-realm-fixture writes a synthetic client archive for the Realm UI probe.
package main

import (
	"encoding/binary"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"Meld/internal/mpq"
)

func dbc(fields uint32, row []uint32, strings string) []byte {
	records := uint32(0)
	if row != nil {
		records = 1
	}
	data := []byte("WDBC")
	for _, value := range []uint32{records, fields, 4 * fields, uint32(len(strings))} {
		data = binary.LittleEndian.AppendUint32(data, value)
	}
	for i := uint32(0); i < fields && row != nil; i++ {
		var value uint32
		if i < uint32(len(row)) {
			value = row[i]
		}
		data = binary.LittleEndian.AppendUint32(data, value)
	}
	return append(data, strings...)
}

func writeFixture(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	files := []mpq.File{
		{Name: `DBFilesClient\Map.dbc`, Data: dbc(2, []uint32{0, 1}, "\x00Azeroth\x00")},
		{Name: `DBFilesClient\CreatureDisplayInfo.dbc`, Data: dbc(9, []uint32{100, 1}, "\x00")},
		{Name: `DBFilesClient\CreatureModelData.dbc`, Data: dbc(3, []uint32{1, 0, 1}, "\x00Creature\\Fixture\\Fixture.mdx\x00")},
		{Name: `DBFilesClient\GameObjectDisplayInfo.dbc`, Data: dbc(3, nil, "\x00")},
	}
	// The command accepts a new folder or archive name only.
	f, err := os.OpenFile(filepath.Join(dir, "base.MPQ"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(mpq.Write(files)); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: meld-realm-fixture DATA_DIR")
		os.Exit(2)
	}
	if err := writeFixture(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
