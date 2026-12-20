// Package media reads video track headers without decoding frames or invoking FFmpeg.
package media

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	mp4 "github.com/abema/go-mp4"
	"github.com/at-wat/ebml-go"
	"github.com/at-wat/ebml-go/webm"
	"golang.org/x/image/riff"
)

type Info struct {
	MIME    string  `json:"mime"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	Codec   string  `json:"codec"`
	Seconds float64 `json:"seconds"`
}

var formats = map[string]string{".mp4": "video/mp4", ".mov": "video/quicktime", ".m4v": "video/mp4", ".webm": "video/webm", ".mkv": "video/x-matroska", ".avi": "video/x-msvideo"}
var invalid = errors.New("no readable video track in file")

func Probe(f *os.File) (m Info, err error) {
	ext := strings.ToLower(filepath.Ext(f.Name()))
	m.MIME = formats[ext]
	switch ext {
	case ".mp4", ".mov", ".m4v":
		err = m.movie(f)
	case ".webm", ".mkv":
		err = m.matroska(f)
	case ".avi":
		err = m.avi(f)
	default:
		return m, errors.New("expected MP4, MOV, M4V, WebM, MKV or AVI")
	}
	if err != nil || m.Width <= 0 || m.Height <= 0 || math.IsNaN(m.Seconds) || math.IsInf(m.Seconds, 0) || m.Seconds < 0 {
		return m, invalid
	}
	return m, nil
}

func (m *Info) movie(f *os.File) error {
	moov := mp4.BoxTypeMoov()
	boxes, err := mp4.ExtractBoxWithPayload(f, nil, mp4.BoxPath{moov, mp4.BoxTypeMvhd()})
	if err != nil || len(boxes) == 0 {
		return invalid
	}
	h := boxes[0].Payload.(*mp4.Mvhd)
	if h.Timescale != 0 {
		m.Seconds = float64(h.GetDuration()) / float64(h.Timescale)
	}
	tracks, err := mp4.ExtractBox(f, nil, mp4.BoxPath{moov, mp4.BoxTypeTrak()})
	if err != nil {
		return err
	}
	for _, track := range tracks {
		mdia := mp4.BoxTypeMdia()
		handlers, e := mp4.ExtractBoxWithPayload(f, track, mp4.BoxPath{mdia, mp4.BoxTypeHdlr()})
		if e != nil || len(handlers) == 0 || handlers[0].Payload.(*mp4.Hdlr).HandlerType != [4]byte{'v', 'i', 'd', 'e'} {
			continue
		}
		headers, e := mp4.ExtractBoxWithPayload(f, track, mp4.BoxPath{mp4.BoxTypeTkhd()})
		if e != nil || len(headers) == 0 {
			continue
		}
		tk := headers[0].Payload.(*mp4.Tkhd)
		m.Width, m.Height = int(tk.GetWidthInt()), int(tk.GetHeightInt())
		entries, e := mp4.ExtractBox(f, track, mp4.BoxPath{mdia, mp4.BoxTypeMinf(), mp4.BoxTypeStbl(), mp4.BoxTypeStsd()})
		if e != nil || len(entries) == 0 {
			return invalid
		}
		// Skip full-box flags, entry count and first sample entry size to reach its FourCC.
		box := entries[0]
		if box.Size < box.HeaderSize+16 {
			return invalid
		}
		var codec [4]byte
		if _, e = f.ReadAt(codec[:], int64(box.Offset+box.HeaderSize+12)); e != nil {
			return e
		}
		m.Codec = string(codec[:])
		switch m.Codec {
		case "avc1", "avc3":
			m.Codec = "h264"
		case "hvc1", "hev1":
			m.Codec = "hevc"
		case "mp4v":
			m.Codec = "mpeg4"
		}
		return nil
	}
	return invalid
}

func (m *Info) matroska(f *os.File) error {
	var header struct {
		Segment struct {
			Info struct {
				TimecodeScale uint64
				Duration      float64
			}
			Tracks webm.Tracks `ebml:"Tracks,stop"`
		}
	}
	err := ebml.Unmarshal(io.LimitReader(f, 32<<20), &header, ebml.WithIgnoreUnknown(true))
	if err != nil && !errors.Is(err, ebml.ErrReadStopped) {
		return err
	}
	info := header.Segment.Info
	if info.TimecodeScale == 0 {
		info.TimecodeScale = 1e6
	}
	m.Seconds = info.Duration * float64(info.TimecodeScale) / 1e9
	for _, t := range header.Segment.Tracks.TrackEntry {
		if t.TrackType == 1 && t.Video != nil {
			m.Width, m.Height = int(t.Video.PixelWidth), int(t.Video.PixelHeight)
			m.Codec = strings.ToLower(strings.TrimPrefix(t.CodecID, "V_"))
			return nil
		}
	}
	return invalid
}

func (m *Info) avi(f *os.File) error {
	kind, r, err := riff.NewReader(f)
	if err != nil || string(kind[:]) != "AVI " {
		return invalid
	}
	tag, n, body, err := r.Next()
	if err != nil || tag != riff.LIST {
		return invalid
	}
	kind, hd, err := riff.NewListReader(n, body)
	if err != nil || string(kind[:]) != "hdrl" {
		return invalid
	}
	for {
		tag, n, b, e := hd.Next()
		if e != nil {
			return e
		}
		if tag != riff.LIST {
			continue
		}
		kind, list, e := riff.NewListReader(n, b)
		if e != nil || string(kind[:]) != "strl" {
			continue
		}
		tag, _, stream, e := list.Next()
		if e != nil || string(tag[:]) != "strh" {
			continue
		}
		var buf [40]byte
		if _, e = io.ReadFull(stream, buf[:]); e != nil || string(buf[:4]) != "vids" {
			continue
		}
		u := binary.LittleEndian.Uint32
		m.Codec = string(buf[4:8])
		if rate := u(buf[24:]); rate != 0 {
			m.Seconds = float64(u(buf[32:])) * float64(u(buf[20:])) / float64(rate)
		}
		tag, _, format, e := list.Next()
		if e != nil || string(tag[:]) != "strf" {
			return invalid
		}
		if _, e = io.ReadFull(format, buf[:]); e != nil {
			return e
		}
		m.Width, m.Height = int(u(buf[4:])), int(math.Abs(float64(int32(u(buf[8:])))))
		return nil
	}
}
