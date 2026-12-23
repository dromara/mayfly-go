package mcm

import (
	"encoding/json"
	"io"
	"mayfly-go/pkg/logx"
	"sync"
	"time"
)

type RecType string

const (
	InputType  RecType = "i"
	OutPutType RecType = "o"
)

type RecHeader struct {
	Version   int   `json:"version"`
	Width     int   `json:"width"`
	Height    int   `json:"height"`
	Timestamp int64 `json:"timestamp"`
	Env       struct {
		Shell string `json:"SHELL"`
		Term  string `json:"TERM"`
	} `json:"env"`
}

func defaultRecHeader() *RecHeader {
	recHeader := new(RecHeader)
	recHeader.Version = 2
	recHeader.Env.Shell = "/bin/bash"
	recHeader.Env.Term = "xterm-256color"
	return recHeader
}

type Recorder struct {
	StartTime      time.Time
	Writer         io.Writer
	writeErrLogged bool
	sync.Mutex
}

func NewRecorder(writer io.Writer) *Recorder {
	return &Recorder{
		StartTime: time.Now(),
		Writer:    writer,
	}
}

func (rec *Recorder) WriteHeader(height, width int) {
	header := defaultRecHeader()
	header.Timestamp = rec.StartTime.Unix()
	header.Height = height
	header.Width = width
	rec.writeLine(header)
}

func (rec *Recorder) WriteData(rectype RecType, data string) {
	recData := make([]any, 3)
	recData[0] = float64(time.Since(rec.StartTime).Microseconds()) / float64(1000000)
	recData[1] = rectype
	recData[2] = data
	rec.writeLine(recData)
}

// writeLine 将记录序列化后整行写入；写失败只提示一次，避免录像持续失败时刷屏
func (rec *Recorder) writeLine(v any) {
	if rec.writeErrLogged {
		return
	}
	b, err := json.Marshal(v)
	if err != nil {
		rec.writeErrLogged = true
		logx.Errorf("terminal recorder marshal failed: %v", err)
		return
	}
	b = append(b, '\r', '\n')
	if _, err := rec.Writer.Write(b); err != nil {
		rec.writeErrLogged = true
		logx.Errorf("terminal recorder write failed: %v", err)
	}
}
