//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	k32                   = syscall.NewLazyDLL("kernel32.dll")
	pGetLogicalDrives     = k32.NewProc("GetLogicalDrives")
	pGetDriveTypeW        = k32.NewProc("GetDriveTypeW")
	pGetVolumeInformation = k32.NewProc("GetVolumeInformationW")
	pGetDiskFreeSpaceEx   = k32.NewProc("GetDiskFreeSpaceExW")
	pSetErrorMode         = k32.NewProc("SetErrorMode")
)

const (
	fileFlagNoBuffering   = 0x20000000
	fileFlagWriteThrough  = 0x80000000
	fileFlagSequential    = 0x08000000
	ioctlStorageQueryProp = 0x002D1400
	errDiskFull           = syscall.Errno(112)
	errHandleDiskFull     = syscall.Errno(39)
)

func init() {
	// evita a janela "Não há disco na unidade" ao consultar leitores de cartão vazios
	pSetErrorMode.Call(0x0001 | 0x8000)
}

// ---------- arquivos sem cache (NO_BUFFERING + WRITE_THROUGH) ----------

type winFile struct{ h syscall.Handle }

func (f *winFile) Write(p []byte) error {
	var n uint32
	for len(p) > 0 {
		if err := syscall.WriteFile(f.h, p, &n, nil); err != nil {
			return err
		}
		if n == 0 {
			return errors.New("gravação retornou 0 bytes")
		}
		p = p[n:]
	}
	return nil
}

func (f *winFile) Read(p []byte) (int, error) {
	var n uint32
	err := syscall.ReadFile(f.h, p, &n, nil)
	return int(n), err
}

func (f *winFile) SeekTo(off int64) error {
	_, err := syscall.Seek(f.h, off, 0)
	return err
}

func (f *winFile) Close() error { return syscall.CloseHandle(f.h) }

func createTestFile(path string) (testWriter, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_WRITE, 0, nil, syscall.CREATE_ALWAYS,
		syscall.FILE_ATTRIBUTE_NORMAL|fileFlagNoBuffering|fileFlagWriteThrough|fileFlagSequential, 0)
	if err != nil {
		return nil, err
	}
	return &winFile{h}, nil
}

func openTestFile(path string) (testReader, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL|fileFlagNoBuffering|fileFlagSequential, 0)
	if err != nil {
		return nil, err
	}
	return &winFile{h}, nil
}

func isDiskFull(err error) bool {
	return errors.Is(err, errDiskFull) || errors.Is(err, errHandleDiskFull)
}

func diskFree(root string) (free, total uint64, err error) {
	p, _ := syscall.UTF16PtrFromString(root)
	var avail, tot, totFree uint64
	r, _, e := pGetDiskFreeSpaceEx.Call(uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&tot)), uintptr(unsafe.Pointer(&totFree)))
	if r == 0 {
		return 0, 0, e
	}
	return avail, tot, nil
}

// ---------- lista de unidades ----------

var busNames = map[uint32]string{
	1: "SCSI", 2: "ATAPI", 3: "ATA", 4: "FireWire", 6: "Fibre", 7: "USB", 8: "RAID",
	9: "iSCSI", 10: "SAS", 11: "SATA", 12: "SD", 13: "MMC", 14: "Virtual", 15: "Virtual",
	16: "Espaços", 17: "NVMe", 19: "UFS",
}

func deviceInfo(letter string) (bus, model string) {
	p, _ := syscall.UTF16PtrFromString(`\\.\` + letter)
	h, err := syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return "", ""
	}
	defer syscall.CloseHandle(h)
	var query [12]byte // PropertyId=0 (StorageDeviceProperty), QueryType=0
	out := make([]byte, 1024)
	var ret uint32
	if err := syscall.DeviceIoControl(h, ioctlStorageQueryProp, &query[0], uint32(len(query)), &out[0], uint32(len(out)), &ret, nil); err != nil || ret < 32 {
		return "", ""
	}
	u32 := func(o int) uint32 { return *(*uint32)(unsafe.Pointer(&out[o])) }
	str := func(o uint32) string {
		if o == 0 || o >= ret {
			return ""
		}
		end := o
		for end < ret && out[end] != 0 {
			end++
		}
		return strings.TrimSpace(string(out[o:end]))
	}
	vendor, product := str(u32(12)), str(u32(16))
	model = strings.TrimSpace(vendor + " " + product)
	bus = busNames[u32(28)]
	return
}

func listDrives() []DriveInfo {
	mask, _, _ := pGetLogicalDrives.Call()
	sys := strings.ToUpper(os.Getenv("SystemDrive"))
	if sys == "" {
		sys = "C:"
	}
	var out []DriveInfo
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := string(rune('A'+i)) + ":"
		root := letter + `\`
		rp, _ := syscall.UTF16PtrFromString(root)
		t, _, _ := pGetDriveTypeW.Call(uintptr(unsafe.Pointer(rp)))
		var typ string
		switch t {
		case 2:
			typ = "Removível"
		case 3:
			typ = "Fixo"
		case 6:
			typ = "RAM disk"
		default:
			continue // CD/DVD, rede, desconhecido
		}
		label := make([]uint16, 261)
		fs := make([]uint16, 261)
		r, _, _ := pGetVolumeInformation.Call(uintptr(unsafe.Pointer(rp)), uintptr(unsafe.Pointer(&label[0])), 261,
			0, 0, 0, uintptr(unsafe.Pointer(&fs[0])), 261)
		if r == 0 {
			continue // sem mídia
		}
		free, total, err := diskFree(root)
		if err != nil {
			continue
		}
		bus, model := deviceInfo(letter)
		d := DriveInfo{
			Root: root, Letter: letter, Label: syscall.UTF16ToString(label), FS: syscall.UTF16ToString(fs),
			Type: typ, Bus: bus, Model: model, Total: total, Free: free, System: letter == sys,
		}
		d.HasTestFiles = len(listTestFiles(filepath.Join(root, testDirName))) > 0
		out = append(out, d)
	}
	return out
}

