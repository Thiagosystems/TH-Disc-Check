//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func waitDone(t *testing.T) Status {
	t.Helper()
	for i := 0; i < 600; i++ {
		s := engine.Snapshot()
		if !s.Running {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timeout")
	return Status{}
}

func setup(t *testing.T, free int64) string {
	dir := t.TempDir()
	os.Setenv("THDC_DIRS", dir)
	os.Setenv("THDC_FREE", itoa(free))
	return dir
}

func itoa(n int64) string { return fmtInt(n) }
func fmtInt(n int64) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

// Unidade boa: tudo íntegro, cobre todo o espaço livre.
func TestGoodDrive(t *testing.T) {
	dir := setup(t, reserve+40<<20)
	if err := engine.Start(StartReq{Drive: dir, Mode: "full", DeleteAfter: true}); err != nil {
		t.Fatal(err)
	}
	s := waitDone(t)
	if s.Error != "" || s.Result == nil {
		t.Fatalf("erro: %v", s.Error)
	}
	r := s.Result
	t.Logf("%s | %s", r.Title, r.Detail)
	if r.Verdict != "ok" || r.Bad != 0 || r.Tested != 40<<20 {
		t.Fatalf("esperava ok/40MB, veio %s bad=%d tested=%d", r.Verdict, r.Bad, r.Tested)
	}
	if _, err := os.Stat(filepath.Join(dir, testDirName)); !os.IsNotExist(err) {
		t.Fatal("arquivos de teste não foram apagados")
	}
}

// Unidade falsa: depois de gravar, simula o "dar a volta" — o final dos dados
// é substituído pelo conteúdo do começo (como fazem pen drives falsificados).
func TestFakeDrive(t *testing.T) {
	dir := setup(t, reserve+48<<20)
	if err := engine.Start(StartReq{Drive: dir, Mode: "full", DeleteAfter: false}); err != nil {
		t.Fatal(err)
	}
	s := waitDone(t)
	if s.Result == nil || s.Result.Verdict != "ok" {
		t.Fatalf("1ª passada deveria ser ok: %+v %s", s.Result, s.Error)
	}
	f := filepath.Join(dir, testDirName, "0001"+testExt)
	data, _ := os.ReadFile(f)
	realCap := 20 << 20 // "capacidade real" de 20 MB
	copy(data[realCap:], data[:len(data)-realCap])
	os.Chmod(f, 0o644)
	os.WriteFile(f, data, 0o644)

	if err := engine.Start(StartReq{Drive: dir, Mode: "verify", DeleteAfter: true}); err != nil {
		t.Fatal(err)
	}
	s = waitDone(t)
	if s.Result == nil {
		t.Fatalf("sem resultado: %s", s.Error)
	}
	r := s.Result
	t.Logf("%s | %s", r.Title, r.Detail)
	if r.Verdict != "fake" || r.FirstBad != int64(realCap) || r.Bad != int64(48<<20-realCap) {
		t.Fatalf("detecção errada: verdict=%s firstBad=%d bad=%d", r.Verdict, r.FirstBad, r.Bad)
	}
}

// Poucos setores ruins espalhados => "defeito".
func TestFewBadSectors(t *testing.T) {
	dir := setup(t, reserve+32<<20)
	engine.Start(StartReq{Drive: dir, Mode: "full", DeleteAfter: false})
	waitDone(t)
	f := filepath.Join(dir, testDirName, "0001"+testExt)
	data, _ := os.ReadFile(f)
	data[5<<20+10] ^= 0xFF
	data[17<<20+4097] ^= 0x01
	os.Chmod(f, 0o644)
	os.WriteFile(f, data, 0o644)
	engine.Start(StartReq{Drive: dir, Mode: "verify", DeleteAfter: true})
	r := waitDone(t).Result
	t.Logf("%s | %s", r.Title, r.Detail)
	if r.Bad != 2*SectorSize || r.Title != "Unidade com DEFEITO" {
		t.Fatalf("bad=%d title=%s", r.Bad, r.Title)
	}
}

// Arquivo truncado (dados sumiram) e cabeçalho do 1º arquivo destruído.
func TestTruncatedAndHeader(t *testing.T) {
	dir := setup(t, reserve+(FileSize+8<<20)) // 2 arquivos
	engine.Start(StartReq{Drive: dir, Mode: "full", DeleteAfter: false})
	if r := waitDone(t).Result; r == nil || r.Verdict != "ok" {
		t.Fatalf("1ª passada: %+v", r)
	}
	f1 := filepath.Join(dir, testDirName, "0001"+testExt)
	f2 := filepath.Join(dir, testDirName, "0002"+testExt)
	os.Chmod(f1, 0o644)
	fh, _ := os.OpenFile(f1, os.O_WRONLY, 0)
	fh.WriteAt(make([]byte, 64), 0) // destrói cabeçalho
	fh.Close()
	os.Truncate(f2, 4<<20) // 2º arquivo perdeu 4 MB
	engine.Start(StartReq{Drive: dir, Mode: "verify", DeleteAfter: true})
	r := waitDone(t).Result
	t.Logf("%s | %s | notes=%v", r.Title, r.Detail, r.Notes)
	if r.Verdict != "fake" || r.FirstBad != 0 || r.Bad != int64(SectorSize)+(8<<20-4<<20) {
		t.Fatalf("verdict=%s firstBad=%d bad=%d", r.Verdict, r.FirstBad, r.Bad)
	}
}

func TestSpeedAndCancel(t *testing.T) {
	dir := setup(t, reserve+200<<20)
	engine.Start(StartReq{Drive: dir, Mode: "speed"})
	r := waitDone(t).Result
	if r == nil || r.Verdict != "speed" {
		t.Fatalf("speed: %+v", r)
	}
	t.Logf("%s | %s", r.Title, r.Detail)
	if _, err := os.Stat(filepath.Join(dir, testDirName+"_speed")); !os.IsNotExist(err) {
		t.Fatal("pasta do teste de velocidade ficou para trás")
	}
	setup(t, reserve+3*FileSize)
	d2 := os.Getenv("THDC_DIRS")
	engine.Start(StartReq{Drive: d2, Mode: "full", DeleteAfter: true})
	time.Sleep(300 * time.Millisecond)
	engine.Cancel()
	s := waitDone(t)
	if s.Error == "" {
		t.Fatal("cancelamento não reportado")
	}
	if _, err := os.Stat(filepath.Join(d2, testDirName)); !os.IsNotExist(err) {
		t.Fatal("arquivos não apagados após cancelar")
	}
	t.Log("cancelado:", s.Error)
}

func TestPartial(t *testing.T) {
	dir := setup(t, reserve+2*FileSize)
	engine.Start(StartReq{Drive: dir, Mode: "full", LimitGB: 0.05, DeleteAfter: true})
	r := waitDone(t).Result
	t.Logf("%s | %s", r.Title, r.Detail)
	if r.Verdict != "ok_partial" {
		t.Fatalf("verdict=%s", r.Verdict)
	}
}
