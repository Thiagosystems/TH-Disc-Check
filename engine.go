package main

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const (
	testDirName = "THDiskCheck"
	testExt     = ".thdc"
	reserve     = 64 << 20 // deixa 64 MiB livres para o sistema de arquivos
	speedSize   = 1 << 30  // teste de velocidade usa 1 GiB
)

type DriveInfo struct {
	Root         string `json:"root"`
	Letter       string `json:"letter"`
	Label        string `json:"label"`
	FS           string `json:"fs"`
	Type         string `json:"type"`
	Bus          string `json:"bus"`
	Model        string `json:"model"`
	Total        uint64 `json:"total"`
	Free         uint64 `json:"free"`
	System       bool   `json:"system"`
	HasTestFiles bool   `json:"hasTestFiles"`
}

type Result struct {
	Verdict      string   `json:"verdict"` // ok | ok_partial | fake | warn | error | speed
	Title        string   `json:"title"`
	Detail       string   `json:"detail"`
	Reported     uint64   `json:"reported"`
	UsedBefore   uint64   `json:"usedBefore"`
	Tested       int64    `json:"tested"`
	OK           int64    `json:"ok"`
	Bad          int64    `json:"bad"`
	FirstBad     int64    `json:"firstBad"`
	RealEstimate int64    `json:"realEstimate"`
	WriteMBs     float64  `json:"writeMBs"`
	ReadMBs      float64  `json:"readMBs"`
	WriteErrors  int      `json:"writeErrors"`
	ReadErrors   int      `json:"readErrors"`
	Seconds      float64  `json:"seconds"`
	Notes        []string `json:"notes"`
	Drive        string   `json:"drive"`
	Model        string   `json:"model"`
	FS           string   `json:"fs"`
	Mode         string   `json:"mode"`
	FinishedAt   string   `json:"finishedAt"`
}

type Status struct {
	Running     bool      `json:"running"`
	Mode        string    `json:"mode"`
	Phase       string    `json:"phase"` // idle | write | verify | cleanup | done
	PhaseLabel  string    `json:"phaseLabel"`
	Drive       string    `json:"drive"`
	PhaseTotal  int64     `json:"phaseTotal"`
	PhaseDone   int64     `json:"phaseDone"`
	Percent     float64   `json:"percent"`
	SpeedMBs    float64   `json:"speedMBs"`
	AvgMBs      float64   `json:"avgMBs"`
	ETASec      float64   `json:"etaSec"`
	Elapsed     float64   `json:"elapsed"`
	Bad         int64     `json:"bad"`
	WriteErrors int       `json:"writeErrors"`
	ReadErrors  int       `json:"readErrors"`
	History     []float64 `json:"history"`
	HistPhase   []string  `json:"histPhase"`
	BadCells    []int     `json:"badCells"`
	Result      *Result   `json:"result"`
	Error       string    `json:"error"`
}

type Engine struct {
	mu     sync.Mutex
	st     Status
	cancel atomic.Bool

	start      time.Time
	phaseStart time.Time
	lastT      time.Time
	lastB      int64
}

var engine = &Engine{st: Status{Phase: "idle"}}

func (e *Engine) Snapshot() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.st
	s.History = append([]float64(nil), e.st.History...)
	s.HistPhase = append([]string(nil), e.st.HistPhase...)
	s.BadCells = append([]int(nil), e.st.BadCells...)
	if s.Running {
		s.Elapsed = time.Since(e.start).Seconds()
	}
	return s
}

func (e *Engine) Cancel() { e.cancel.Store(true) }

func (e *Engine) setPhase(phase, label string, total int64) {
	e.mu.Lock()
	e.st.Phase, e.st.PhaseLabel, e.st.PhaseTotal, e.st.PhaseDone = phase, label, total, 0
	e.st.SpeedMBs, e.st.AvgMBs, e.st.ETASec = 0, 0, 0
	e.phaseStart, e.lastT, e.lastB = time.Now(), time.Now(), 0
	e.mu.Unlock()
}

// progress atualiza contadores; weight/base convertem progresso da etapa em % total.
func (e *Engine) progress(done int64, base, weight float64) {
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.st.PhaseDone = done
	if e.st.PhaseTotal > 0 {
		e.st.Percent = base + weight*float64(done)/float64(e.st.PhaseTotal)
	}
	el := now.Sub(e.phaseStart).Seconds()
	if el > 0.2 {
		e.st.AvgMBs = float64(done) / el / 1e6
	}
	if dt := now.Sub(e.lastT).Seconds(); dt >= 1 {
		e.st.SpeedMBs = float64(done-e.lastB) / dt / 1e6
		e.lastT, e.lastB = now, done
		e.st.History = append(e.st.History, e.st.SpeedMBs)
		e.st.HistPhase = append(e.st.HistPhase, e.st.Phase)
		if len(e.st.History) > 900 {
			e.st.History = e.st.History[len(e.st.History)-900:]
			e.st.HistPhase = e.st.HistPhase[len(e.st.HistPhase)-900:]
		}
	}
	if e.st.AvgMBs > 0 {
		e.st.ETASec = float64(e.st.PhaseTotal-done) / (e.st.AvgMBs * 1e6)
	}
}

func (e *Engine) addErr(write bool, bad int64) {
	e.mu.Lock()
	if write {
		e.st.WriteErrors++
	} else {
		e.st.ReadErrors++
	}
	e.st.Bad += bad
	e.mu.Unlock()
}

const mapCells = 400

// markMap registra no mapa visual quais regiões do disco tiveram erro.
func (e *Engine) markMap(from, n int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t := e.st.PhaseTotal
	if t <= 0 || n <= 0 {
		return
	}
	a := int(from * mapCells / t)
	b := int((from + n - 1) * mapCells / t)
	seen := map[int]bool{}
	for _, c := range e.st.BadCells {
		seen[c] = true
	}
	for c := a; c <= b && c < mapCells; c++ {
		if !seen[c] {
			e.st.BadCells = append(e.st.BadCells, c)
			seen[c] = true
		}
	}
}

func (e *Engine) addBad(n int64) {
	e.mu.Lock()
	e.st.Bad += n
	e.mu.Unlock()
}

type StartReq struct {
	Drive       string  `json:"drive"`
	Mode        string  `json:"mode"` // full | speed | verify
	LimitGB     float64 `json:"limitGB"`
	DeleteAfter bool    `json:"deleteAfter"`
}

func (e *Engine) Start(req StartReq) error {
	drv, ok := findDrive(req.Drive)
	if !ok {
		return errors.New("unidade não encontrada")
	}
	if drv.System {
		return errors.New("por segurança, a unidade do Windows não pode ser testada")
	}
	e.mu.Lock()
	if e.st.Running {
		e.mu.Unlock()
		return errors.New("já existe um teste em andamento")
	}
	e.st = Status{Running: true, Mode: req.Mode, Phase: "prep", PhaseLabel: "Preparando", Drive: drv.Letter}
	e.start = time.Now()
	e.mu.Unlock()
	e.cancel.Store(false)

	go func() {
		var res *Result
		var err error
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("erro interno: %v", r)
			}
			e.mu.Lock()
			e.st.Running = false
			e.st.Phase = "done"
			if err != nil {
				e.st.Error = err.Error()
			}
			if res != nil {
				res.Seconds = time.Since(e.start).Seconds()
				res.FinishedAt = time.Now().Format("02/01/2006 15:04:05")
				res.Drive, res.Model, res.FS, res.Mode = drv.Letter, drv.Model, drv.FS, req.Mode
				e.st.Result = res
				e.st.Percent = 100
			}
			e.mu.Unlock()
		}()
		switch req.Mode {
		case "full":
			res, err = e.runFull(drv, req)
		case "speed":
			res, err = e.runSpeed(drv)
		case "verify":
			res, err = e.runVerifyOnly(drv, req)
		default:
			err = errors.New("modo inválido")
		}
	}()
	return nil
}

func randSeed() uint64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return uint64(time.Now().UnixNano())
	}
	return binary.LittleEndian.Uint64(b[:])
}

func alignedBuffer(n int) []byte {
	raw := make([]byte, n+SectorSize)
	off := int(uintptr(unsafe.Pointer(&raw[0])) & (SectorSize - 1))
	if off != 0 {
		off = SectorSize - off
	}
	return raw[off : off+n]
}

func testDir(drv DriveInfo) string { return filepath.Join(drv.Root, testDirName) }

type testFile struct {
	Path  string
	Index int
	Size  int64
}

func listTestFiles(dir string) []testFile {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []testFile
	for _, en := range ents {
		n := en.Name()
		if en.IsDir() || !strings.HasSuffix(strings.ToLower(n), testExt) {
			continue
		}
		idx, err := strconv.Atoi(strings.TrimSuffix(n, n[len(n)-len(testExt):]))
		if err != nil {
			continue
		}
		info, err := en.Info()
		if err != nil {
			continue
		}
		out = append(out, testFile{filepath.Join(dir, n), idx, info.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

func removeTestFiles(dir string) {
	for _, f := range listTestFiles(dir) {
		os.Remove(f.Path)
	}
	os.Remove(dir) // só apaga se estiver vazia
}

// writePhase grava `plan` bytes em arquivos de até 1 GiB. Devolve quanto foi gravado.
func (e *Engine) writePhase(dir string, seed uint64, plan int64, base, weight float64, notes *[]string) (int64, error) {
	buf := alignedBuffer(BlockSize)
	e.setPhase("write", "Gravando dados de teste", plan)
	var written int64
	idx := 1
	for written < plan {
		size := plan - written
		if size > FileSize {
			size = FileSize
		}
		path := filepath.Join(dir, fmt.Sprintf("%04d%s", idx, testExt))
		w, err := createTestFile(path)
		if err != nil {
			if isDiskFull(err) {
				*notes = append(*notes, "O disco encheu antes do previsto; o teste usou o espaço que realmente coube.")
				break
			}
			return written, fmt.Errorf("não foi possível criar %s: %v", filepath.Base(path), err)
		}
		h := fileHeader{Seed: seed, Index: uint32(idx), Size: uint64(size), GlobalOff: uint64(written)}
		var off int64
		stop := false
		for off < size {
			if e.cancel.Load() {
				w.Close()
				return written + off, errCancelled
			}
			expectedBlock(buf, h, uint64(off))
			if err := w.Write(buf); err != nil {
				if isDiskFull(err) {
					*notes = append(*notes, fmt.Sprintf("O disco encheu em %s (antes do espaço livre informado).", fmtBytes(written+off)))
				} else {
					e.addErr(true, 0)
					*notes = append(*notes, fmt.Sprintf("Erro de gravação em %s: %v", fmtBytes(written+off), err))
				}
				stop = true
				break
			}
			off += BlockSize
			e.progress(written+off, base, weight)
		}
		if cerr := w.Close(); cerr != nil && !stop {
			e.addErr(true, 0)
			*notes = append(*notes, fmt.Sprintf("Erro ao finalizar %s: %v", filepath.Base(path), cerr))
		}
		if stop {
			// arquivo parcial: trunca para o que foi realmente gravado
			if off == 0 {
				os.Remove(path)
			} else {
				os.Truncate(path, off)
			}
			written += off
			break
		}
		written += size
		idx++
	}
	return written, nil
}

var errCancelled = errors.New("cancelado")

type verifyOut struct {
	Tested, OK, Bad, FirstBad int64
	Seconds                   float64
}

// verifyPhase lê e compara todos os arquivos de teste da pasta.
// expectTotal (>0) é quanto foi gravado nesta sessão: o que faltar conta como perdido.
func (e *Engine) verifyPhase(dir string, knownSeed uint64, haveSeed bool, expectTotal int64, base, weight float64, notes *[]string) (verifyOut, error) {
	out := verifyOut{FirstBad: -1}
	files := listTestFiles(dir)
	if len(files) == 0 && expectTotal <= 0 {
		return out, errors.New("nenhum arquivo de teste encontrado nesta unidade")
	}
	buf := alignedBuffer(BlockSize)
	exp := make([]byte, BlockSize)

	// 1ª passada: lê o cabeçalho de cada arquivo (posição e tamanho originais)
	type plan struct {
		f        testFile
		h        fileHeader
		hdrOK    bool
		expected int64 // tamanho que o arquivo deveria ter
		global   int64
	}
	plans := make([]plan, len(files))
	counts := map[uint64]int{}
	for i, f := range files {
		plans[i].f = f
		if r, err := openTestFile(f.Path); err == nil {
			n, _ := readFull(r, buf)
			r.Close()
			if h, err := parseHeader(buf[:n]); err == nil && int(h.Index) == f.Index {
				plans[i].h, plans[i].hdrOK = h, true
				counts[h.Seed]++
			}
		}
	}
	seed := knownSeed
	if !haveSeed {
		best := 0
		for sd, c := range counts {
			if c > best {
				seed, best = sd, c
			}
		}
		if best == 0 {
			return out, errors.New("os arquivos de teste estão todos corrompidos (nenhum cabeçalho válido) — sinal forte de unidade falsa ou defeituosa")
		}
	}
	var cursor int64
	for i := range plans {
		p := &plans[i]
		if p.hdrOK && p.h.Seed == seed {
			p.global, p.expected = int64(p.h.GlobalOff), int64(p.h.Size)
		} else {
			p.hdrOK = false
			p.global, p.expected = cursor, p.f.Size
			if p.expected < FileSize && i < len(plans)-1 {
				p.expected = FileSize // arquivos do meio sempre têm 1 GiB
			}
		}
		cursor = p.global + p.expected
	}
	var total int64
	if len(plans) > 0 {
		total = cursor
	}
	if expectTotal > total {
		total = expectTotal
	}
	markBad := func(from, n int64, why string) {
		if n <= 0 {
			return
		}
		out.Bad += n
		e.addBad(n)
		e.markMap(from, n)
		if out.FirstBad < 0 || from < out.FirstBad {
			out.FirstBad = from
		}
		if why != "" {
			*notes = appendOnce(*notes, why)
		}
	}

	e.setPhase("verify", "Verificando dados gravados", total)
	t0 := time.Now()
	var done, covered int64
	for _, p := range plans {
		if p.global > covered {
			markBad(covered, p.global-covered, fmt.Sprintf("Dados de teste sumiram entre %s e %s.", fmtBytes(covered), fmtBytes(p.global)))
			done += p.global - covered
		}
		h := fileHeader{Seed: seed, Index: uint32(p.f.Index), Size: uint64(p.expected), GlobalOff: uint64(p.global)}
		readable := p.f.Size
		if readable > p.expected {
			readable = p.expected
		}
		if readable < p.expected {
			markBad(p.global+readable, p.expected-readable,
				fmt.Sprintf("%s ficou menor que o gravado: %s perdidos.", filepath.Base(p.f.Path), fmtBytes(p.expected-readable)))
		}
		r, err := openTestFile(p.f.Path)
		if err != nil {
			e.addErr(false, 0)
			markBad(p.global, readable, fmt.Sprintf("Não foi possível abrir %s: %v", filepath.Base(p.f.Path), err))
			done += p.expected
			covered = p.global + p.expected
			e.progress(done, base, weight)
			continue
		}
		var off int64
		for off < readable {
			if e.cancel.Load() {
				r.Close()
				return out, errCancelled
			}
			want := int64(BlockSize)
			if readable-off < want {
				want = readable - off
			}
			n, rerr := readFull(r, buf[:roundUp(want)])
			if int64(n) > want {
				n = int(want)
			}
			expectedBlock(exp, h, uint64(off))
			if b, first := compareBlock(buf[:n], exp[:n]); b > 0 {
				markBad(p.global+off+first, b, "")
			}
			if int64(n) < want {
				e.addErr(false, 0)
				msg := ""
				if rerr != nil && rerr != errShort {
					msg = fmt.Sprintf("Erro de leitura em %s: %v", fmtBytes(p.global+off+int64(n)), rerr)
				}
				markBad(p.global+off+int64(n), want-int64(n), msg)
				if r.SeekTo(off+want) != nil {
					markBad(p.global+off+want, readable-off-want, "")
					done += readable - off
					off = readable
					break
				}
			}
			off += want
			done += want
			e.progress(done, base, weight)
		}
		r.Close()
		done += p.expected - readable
		covered = p.global + p.expected
	}
	if total > covered {
		markBad(covered, total-covered, fmt.Sprintf("Faltam %s de dados de teste no fim (arquivos sumiram).", fmtBytes(total-covered)))
	}
	out.Tested = total
	out.OK = total - out.Bad
	if out.OK < 0 {
		out.OK = 0
	}
	out.Seconds = time.Since(t0).Seconds()
	return out, nil
}

func roundUp(n int64) int64 {
	return (n + SectorSize - 1) / SectorSize * SectorSize
}

var errShort = errors.New("arquivo menor que o esperado")

func readFull(r testReader, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
		if n == 0 {
			return total, errShort
		}
	}
	return total, nil
}

func appendOnce(notes []string, s string) []string {
	if len(notes) >= 12 {
		if notes[len(notes)-1] != "(mais erros omitidos)" {
			notes = append(notes, "(mais erros omitidos)")
		}
		return notes
	}
	return append(notes, s)
}

func (e *Engine) runFull(drv DriveInfo, req StartReq) (*Result, error) {
	dir := testDir(drv)
	removeTestFiles(dir) // remove sobras de testes anteriores
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("não foi possível criar a pasta de teste: %v", err)
	}
	free, total, err := diskFree(drv.Root)
	if err != nil {
		return nil, err
	}
	res := &Result{Reported: total, UsedBefore: total - free, FirstBad: -1}
	avail := int64(free) - reserve
	if avail < 16<<20 {
		return nil, errors.New("espaço livre insuficiente para testar (mínimo ~80 MB). Libere espaço e tente de novo")
	}
	plan := avail
	partial := false
	if req.LimitGB > 0 {
		lim := int64(req.LimitGB * (1 << 30))
		if lim < plan {
			plan, partial = lim, true
		}
	}
	plan = plan / BlockSize * BlockSize
	seed := randSeed()
	written, err := e.writePhase(dir, seed, plan, 0, 50, &res.Notes)
	if err == errCancelled {
		e.cleanup(dir, req.DeleteAfter)
		return nil, errors.New("teste cancelado pelo usuário")
	}
	if err != nil {
		return nil, err
	}
	res.WriteMBs = e.Snapshot().AvgMBs
	if written < plan && !partial {
		partial = float64(written) < 0.97*float64(avail)
	}
	v, err := e.verifyPhase(dir, seed, true, written, 50, 50, &res.Notes)
	if err == errCancelled {
		e.cleanup(dir, req.DeleteAfter)
		return nil, errors.New("teste cancelado pelo usuário")
	}
	if err != nil {
		res.Notes = append(res.Notes, err.Error())
		v = verifyOut{Tested: written, Bad: written, FirstBad: 0}
	}
	if v.Seconds > 0 {
		res.ReadMBs = float64(v.Tested) / v.Seconds / 1e6
	}
	fillVerdict(res, v, partial)
	s := e.Snapshot()
	res.WriteErrors, res.ReadErrors = s.WriteErrors, s.ReadErrors
	if res.WriteErrors > 0 && res.Verdict == "ok" {
		res.Verdict = "warn"
		res.Title = "Dados íntegros, mas houve erros de gravação"
		res.Detail = "Tudo que foi gravado voltou certo, porém a unidade apresentou erros durante a gravação. Pode estar falhando ou com mau contato."
	}
	e.cleanup(dir, req.DeleteAfter)
	return res, nil
}

func (e *Engine) runVerifyOnly(drv DriveInfo, req StartReq) (*Result, error) {
	dir := testDir(drv)
	free, total, err := diskFree(drv.Root)
	if err != nil {
		return nil, err
	}
	res := &Result{Reported: total, FirstBad: -1}
	var testBytes int64
	for _, f := range listTestFiles(dir) {
		testBytes += f.Size
	}
	if used := int64(total) - int64(free) - testBytes; used > 0 {
		res.UsedBefore = uint64(used)
	}
	v, err := e.verifyPhase(dir, 0, false, 0, 0, 100, &res.Notes)
	if err == errCancelled {
		return nil, errors.New("verificação cancelada pelo usuário")
	}
	if err != nil {
		if strings.Contains(err.Error(), "corrompidos") {
			res.Verdict, res.Title, res.Detail = "fake", "Unidade FALSA ou defeituosa", err.Error()
			res.Tested, res.Bad = testBytes, testBytes
			return res, nil
		}
		return nil, err
	}
	if v.Seconds > 0 {
		res.ReadMBs = float64(v.Tested) / v.Seconds / 1e6
	}
	partial := float64(testBytes) < 0.9*float64(int64(free)+testBytes)
	fillVerdict(res, v, partial)
	s := e.Snapshot()
	res.ReadErrors = s.ReadErrors
	e.cleanup(dir, req.DeleteAfter)
	return res, nil
}

func (e *Engine) runSpeed(drv DriveInfo) (*Result, error) {
	dir := filepath.Join(drv.Root, testDirName+"_speed")
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("não foi possível criar a pasta de teste: %v", err)
	}
	defer os.RemoveAll(dir)
	free, total, err := diskFree(drv.Root)
	if err != nil {
		return nil, err
	}
	size := int64(speedSize)
	if avail := int64(free) - reserve; avail < size {
		size = avail / BlockSize * BlockSize
	}
	if size < 64<<20 {
		return nil, errors.New("espaço livre insuficiente para o teste de velocidade (precisa de ~130 MB)")
	}
	res := &Result{Reported: total, UsedBefore: total - free, FirstBad: -1}
	seed := randSeed()
	t0 := time.Now()
	written, err := e.writePhase(dir, seed, size, 0, 50, &res.Notes)
	if err == errCancelled {
		return nil, errors.New("teste cancelado pelo usuário")
	}
	if err != nil {
		return nil, err
	}
	if s := time.Since(t0).Seconds(); s > 0 {
		res.WriteMBs = float64(written) / s / 1e6
	}
	v, err := e.verifyPhase(dir, seed, true, written, 50, 50, &res.Notes)
	if err == errCancelled {
		return nil, errors.New("teste cancelado pelo usuário")
	}
	if err != nil {
		return nil, err
	}
	if v.Seconds > 0 {
		res.ReadMBs = float64(v.Tested) / v.Seconds / 1e6
	}
	res.Tested, res.OK, res.Bad = v.Tested, v.OK, v.Bad
	res.Verdict = "speed"
	res.Title = fmt.Sprintf("Gravação %.1f MB/s · Leitura %.1f MB/s", res.WriteMBs, res.ReadMBs)
	switch w := res.WriteMBs; {
	case w < 10:
		res.Detail = "Gravação muito lenta — típico de pen drive USB 2.0 ou de baixa qualidade."
	case w < 40:
		res.Detail = "Velocidade razoável. Serve para arquivos do dia a dia."
	case w < 150:
		res.Detail = "Rápido — desempenho típico de USB 3.x de boa qualidade."
	default:
		res.Detail = "Muito rápido — nível de SSD."
	}
	if v.Bad > 0 {
		res.Verdict = "fake"
		res.Detail += fmt.Sprintf(" ATENÇÃO: %s voltaram corrompidos mesmo neste teste curto.", fmtBytes(v.Bad))
	}
	res.Notes = append(res.Notes, fmt.Sprintf("Teste feito com %s, sem cache do Windows.", fmtBytes(written)))
	return res, nil
}

func (e *Engine) cleanup(dir string, del bool) {
	if !del {
		return
	}
	e.setPhase("cleanup", "Apagando arquivos de teste", 0)
	removeTestFiles(dir)
}

func fillVerdict(res *Result, v verifyOut, partial bool) {
	res.Tested, res.OK, res.Bad, res.FirstBad = v.Tested, v.OK, v.Bad, v.FirstBad
	switch {
	case v.Bad == 0 && !partial:
		res.Verdict = "ok"
		res.Title = "Capacidade VERDADEIRA"
		res.Detail = fmt.Sprintf("Todo o espaço livre (%s) foi gravado e lido de volta sem nenhum erro. A unidade tem a capacidade que informa.", fmtBytes(v.Tested))
	case v.Bad == 0:
		res.Verdict = "ok_partial"
		res.Title = "Nenhum erro na parte testada"
		res.Detail = fmt.Sprintf("%s testados sem erro. Para provar a capacidade total, rode o teste em todo o espaço livre.", fmtBytes(v.Tested))
	default:
		res.Verdict = "fake"
		res.RealEstimate = int64(res.UsedBefore) + v.FirstBad
		pct := 100 * float64(v.Bad) / float64(v.Tested)
		res.Title = "Unidade FALSA ou defeituosa"
		res.Detail = fmt.Sprintf("%s de %s voltaram corrompidos (%.1f%%). Os dados começam a se perder a partir de %s — capacidade real estimada: ~%s.",
			fmtBytes(v.Bad), fmtBytes(v.Tested), pct, fmtBytes(v.FirstBad), fmtBytes(res.RealEstimate))
		if pct < 3 {
			res.Detail = fmt.Sprintf("%s corrompidos em %s testados (%.2f%%). Poucos erros espalhados costumam indicar memória desgastada ou com defeito. Não confie dados importantes a ela.",
				fmtBytes(v.Bad), fmtBytes(v.Tested), pct)
			res.Title = "Unidade com DEFEITO"
		}
	}
}

func fmtBytes(n int64) string {
	f := float64(n)
	switch {
	case f >= 1e12:
		return fmt.Sprintf("%.2f TB", f/1e12)
	case f >= 1e9:
		return fmt.Sprintf("%.2f GB", f/1e9)
	case f >= 1e6:
		return fmt.Sprintf("%.1f MB", f/1e6)
	case f >= 1e3:
		return fmt.Sprintf("%.0f KB", f/1e3)
	}
	return fmt.Sprintf("%d B", n)
}

func findDrive(letter string) (DriveInfo, bool) {
	for _, d := range listDrives() {
		if strings.EqualFold(d.Letter, letter) || strings.EqualFold(d.Root, letter) {
			return d, true
		}
	}
	return DriveInfo{}, false
}
