package audio

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	api "github.com/jasonxu591-cmd/lingtu-cli/internal/systems/audio"
)

func Prepare(ctx context.Context, o *Operation, source string) error {
	abs, e := filepath.Abs(source)
	if e != nil {
		return core.Invalid("素材路径无效")
	}
	o.Source = abs
	o.SourceHash, e = Hash(abs)
	if e != nil {
		return e
	}
	switch strings.ToLower(filepath.Ext(abs)) {
	case ".mp3", ".wav", ".ogg":
		o.Upload = abs
	case ".mp4", ".mov", ".mkv", ".webm", ".avi", ".m4v":
		d, e := Dir(o.ID)
		if e != nil {
			return e
		}
		if e = os.MkdirAll(d, 0700); e != nil {
			return e
		}
		executable, e := exec.LookPath("ffmpeg")
		if e != nil {
			return core.Fail("dependency", "视频转写需要ffmpeg，请安装后重试")
		}
		o.Upload = filepath.Join(d, "audio.mp3")
		reserved, err := os.OpenFile(o.Upload, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return core.Fail("conflict", "无法创建私有音轨")
		}
		if err = reserved.Close(); err != nil {
			return err
		}
		// No shell, no network protocols, no extra tracks or video data.
		cmd := exec.CommandContext(ctx, executable, "-nostdin", "-v", "error", "-protocol_whitelist", "file,pipe", "-i", abs, "-map", "0:a:0", "-vn", "-acodec", "libmp3lame", "-b:a", "64k", "-fs", "52428801", "-y", o.Upload)
		if e = cmd.Run(); e != nil {
			os.Remove(o.Upload)
			return core.Invalid("视频无可用首条音轨、文件不可读或ffmpeg提取失败")
		}
		if e = os.Chmod(o.Upload, 0600); e != nil {
			return core.Fail("config", "无法保护临时音轨")
		}
	default:
		return core.Invalid("支持MP3/WAV/OGG音频或MP4/MOV/MKV/WEBM/AVI/M4V视频")
	}
	b, e := ReadUpload(o.Upload)
	if e != nil {
		if o.Upload != o.Source {
			os.Remove(o.Upload)
		}
		return e
	}
	_ = b
	o.UploadHash, e = Hash(o.Upload)
	if e != nil {
		return e
	}
	return o.CheckFiles()
}
func Export(sub *api.Subtitle, format string) ([]byte, error) {
	if sub == nil {
		return nil, core.Fail("not_found", "任务没有可用字幕")
	}
	if format == "json" {
		return nil, core.Invalid("字幕导出格式须为txt、srt或vtt")
	}
	if format == "txt" && sub.Text != "" {
		return []byte(sub.Text + "\n"), nil
	}
	if format != "txt" && format != "srt" && format != "vtt" {
		return nil, core.Invalid("字幕导出格式须为txt、srt或vtt")
	}
	if len(sub.Sentences) == 0 {
		return nil, core.Fail("not_found", "任务没有可导出的句子和时间戳")
	}
	var out strings.Builder
	if format == "vtt" {
		out.WriteString("WEBVTT\n\n")
	}
	for i, s := range sub.Sentences {
		if math.IsNaN(s.Start) || math.IsNaN(s.End) || math.IsInf(s.Start, 0) || math.IsInf(s.End, 0) || s.Start < 0 || s.End < s.Start || s.End > float64(math.MaxInt64/2) {
			return nil, core.Fail("invalid_response", "字幕时间戳无效")
		}
		if format == "txt" {
			out.WriteString(s.Text + "\n")
			continue
		}
		sep := ","
		if format == "vtt" {
			sep = "."
		} else {
			fmt.Fprintf(&out, "%d\n", i+1)
		}
		fmt.Fprintf(&out, "%s --> %s\n%s\n\n", timestamp(s.Start, sep), timestamp(s.End, sep), s.Text)
	}
	return []byte(out.String()), nil
}
func timestamp(ms float64, sep string) string {
	n := int64(math.Round(ms))
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", n/3600000, (n/60000)%60, (n/1000)%60, sep, n%1000)
}
func SaveOutput(path string, b []byte) error {
	abs, e := filepath.Abs(path)
	if e != nil {
		return core.Invalid("输出路径无效")
	}
	f, e := os.CreateTemp(filepath.Dir(abs), ".lingtu-audio-*")
	if e != nil {
		return core.Fail("config", "无法创建输出文件")
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, e = f.Write(b); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Link(f.Name(), abs); e != nil {
		return core.Fail("conflict", "无法保存，目标文件可能已存在")
	}
	return nil
}
