# TH DiskCheck

Checks whether a USB flash drive, external hard drive or memory card **really** has the capacity it reports. Detects fake and faulty drives and measures real speed.

Version 1.1.0 · Windows 10/11 (64-bit) · by Thiagosystems

> The app interface is in Portuguese (Brazil).

## Why

Fake flash drives and memory cards are programmed to report more capacity than they actually have (for example, 128 GB on the label, 8 GB inside). Past the real limit they silently overwrite old data and your files are lost. Windows can't tell; only a write-and-read test reveals it.

## How to use

1. Extract `THDiskCheck.zip` and run `THDiskCheck.exe`. No installation or admin rights needed.
2. Plug in the drive and click it in the list on the left (use **Atualizar** / Refresh if it's missing).
3. Pick a test type and click the red button.

If Windows shows "Windows protected your PC", click **More info** → **Run anyway**. The warning appears because the app has no paid code-signing certificate.

## Test types

| Test (in the app) | What it does | Time |
|---|---|---|
| **Teste de capacidade** (capacity test) | Fills the free space with test data and reads it all back. Proves real capacity. | Minutes to hours, depending on drive speed |
| **Teste de velocidade** (speed test) | Writes and reads 1 GB and shows real MB/s. | A few minutes |
| **Verificar arquivos de teste** (verify test files) | Checks files left by a previous test. | Same as the read phase |

The capacity test can be limited (1, 4, 8, 16 or 32 GB) for a quicker check. Only testing all free space proves full capacity.

## Reading the result

- **Capacidade VERDADEIRA** (genuine capacity): all free space was written and read back with no errors.
- **Nenhum erro na parte testada** (no errors in tested part): the partial test passed; run the full test to be sure.
- **Unidade FALSA ou defeituosa** (fake or faulty): some data came back wrong or went missing. The app shows where data starts getting lost and the **estimated real capacity**.
- **Unidade com DEFEITO** (defective): a few scattered errors, typical of worn-out flash. Don't trust it with important data.

The colored map shows progress: grey = written, green = verified, red = lost data. **Salvar relatório na Área de Trabalho** saves a `.txt` report to your Desktop.

## Safety

- **Your files are not deleted.** The test only uses free space, inside a `THDiskCheck` folder on the drive.
- The Windows drive (C:) is blocked from testing.
- Test files are deleted when done (can be turned off).
- Don't unplug the drive during a test.

## Most reliable result

1. Untick **Apagar os arquivos de teste ao terminar** (delete test files when done).
2. Run the capacity test.
3. Safely eject the drive and plug it back in.
4. Run **Verificar arquivos de teste**.

## How it works (technical)

- Every position on the drive gets a unique data pattern (derived from a random seed and the position). If the drive wraps around and overwrites the beginning, the read-back won't match.
- Writes and reads bypass the Windows cache (`FILE_FLAG_NO_BUFFERING` + `FILE_FLAG_WRITE_THROUGH`), so results come from the drive itself, not RAM.
- 1 GiB files (FAT32-compatible) with a header storing original position and size; truncated or missing files count as lost data.
- Comparison in 4 KiB sectors.

## Building from source

Requires [Go](https://go.dev) 1.22 or newer. No external dependencies.

```
go build -trimpath -ldflags "-H windowsgui -s -w" -o THDiskCheck.exe .
```

Automated tests (non-Windows): `go test ./...`

| File | Contents |
|---|---|
| `gui_windows.go` | Native window (Win32/GDI) |
| `engine.go` | Write, verify and verdict logic |
| `pattern.go` | Data pattern and file header |
| `io_windows.go` | Unbuffered I/O and drive list |
| `io_other.go`, `web_main.go`, `ui/` | Development build for Linux |
| `engine_test.go` | Tests, including a simulated fake drive |
