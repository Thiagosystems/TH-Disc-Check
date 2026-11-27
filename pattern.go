package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
)

const (
	BlockSize  = 1 << 20  // 1 MiB por operação de E/S
	FileSize   = 1 << 30  // arquivos de 1 GiB (compatível com FAT32)
	SectorSize = 4096     // granularidade de comparação/alinhamento
	headerLen  = 64
	magic      = "THDC0001"
)

// mix gera 8 bytes pseudoaleatórios únicos para cada posição do disco.
// Como cada posição tem um conteúdo diferente, um pen drive falso que
// "dá a volta" e regrava por cima do começo é detectado na leitura.
func mix(seed, pos uint64) uint64 {
	z := (seed ^ pos) * 0x9E3779B97F4A7C15
	z ^= z >> 30
	z *= 0xBF58476D1CE4E5B9
	z ^= z >> 27
	z *= 0x94D049BB133111EB
	z ^= z >> 31
	return z
}

// fillBlock preenche buf com o padrão esperado começando no deslocamento global off.
func fillBlock(buf []byte, seed, off uint64) {
	w := off / 8
	for i := 0; i+8 <= len(buf); i += 8 {
		binary.LittleEndian.PutUint64(buf[i:], mix(seed, w))
		w++
	}
}

type fileHeader struct {
	Seed      uint64
	Index     uint32
	Size      uint64 // tamanho total do arquivo em bytes
	GlobalOff uint64 // posição do arquivo dentro do fluxo de teste
}

func putHeader(buf []byte, h fileHeader) {
	copy(buf[0:8], magic)
	binary.LittleEndian.PutUint64(buf[8:], h.Seed)
	binary.LittleEndian.PutUint32(buf[16:], h.Index)
	binary.LittleEndian.PutUint64(buf[20:], h.Size)
	binary.LittleEndian.PutUint64(buf[28:], h.GlobalOff)
	for i := 36; i < headerLen-4; i++ {
		buf[i] = 0
	}
	binary.LittleEndian.PutUint32(buf[headerLen-4:], crc32.ChecksumIEEE(buf[:headerLen-4]))
}

var errBadHeader = errors.New("cabeçalho inválido")

func parseHeader(buf []byte) (fileHeader, error) {
	if len(buf) < headerLen || !bytes.Equal(buf[0:8], []byte(magic)) {
		return fileHeader{}, errBadHeader
	}
	if crc32.ChecksumIEEE(buf[:headerLen-4]) != binary.LittleEndian.Uint32(buf[headerLen-4:]) {
		return fileHeader{}, errBadHeader
	}
	return fileHeader{
		Seed:      binary.LittleEndian.Uint64(buf[8:]),
		Index:     binary.LittleEndian.Uint32(buf[16:]),
		Size:      binary.LittleEndian.Uint64(buf[20:]),
		GlobalOff: binary.LittleEndian.Uint64(buf[28:]),
	}, nil
}

// expectedBlock monta o conteúdo esperado de um bloco (inclui cabeçalho no 1º bloco).
func expectedBlock(buf []byte, h fileHeader, offInFile uint64) {
	fillBlock(buf, h.Seed, h.GlobalOff+offInFile)
	if offInFile == 0 {
		putHeader(buf, h)
	}
}

// compareBlock devolve quantos bytes (em setores de 4 KiB) diferem e o
// deslocamento, dentro do bloco, do primeiro setor ruim (-1 se nenhum).
func compareBlock(got, exp []byte) (bad int64, first int64) {
	first = -1
	for s := 0; s < len(exp); s += SectorSize {
		e := s + SectorSize
		if e > len(exp) {
			e = len(exp)
		}
		if e > len(got) || !bytes.Equal(got[s:e], exp[s:e]) {
			bad += int64(e - s)
			if first < 0 {
				first = int64(s)
			}
		}
	}
	return
}
