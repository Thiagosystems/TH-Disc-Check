package main

const appVersion = "1.1.0"

type testWriter interface {
	Write(p []byte) error
	Close() error
}

type testReader interface {
	Read(p []byte) (int, error)
	SeekTo(off int64) error
	Close() error
}
