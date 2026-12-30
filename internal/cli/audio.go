package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	local "github.com/jasonxu591-cmd/lingtu-cli/internal/audio"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/download"
	api "github.com/jasonxu591-cmd/lingtu-cli/internal/systems/audio"
	"github.com/spf13/cobra"
)

func audioCapability() Capability {
	return Capability{Name: "audio", System: "create", Description: "灵途创作：配音生成、参考音色克隆、音频及视频转文字", Operations: []string{"voices", "clone", "speak", "transcribe", "status", "download", "history"}, Command: func(a *App) *cobra.Command { return a.audioCommand() }}
}
func (a *App) audioCommand() *cobra.Command {
	root := &cobra.Command{Use: "audio", Short: "灵途创作：配音、参考音色克隆及文件转写"}
	root.PersistentFlags().StringVar(&a.CreateOrganization, "organization", "", "指定团队工作区 ID，省略时使用个人工作区")
	var mine bool
	voices := &cobra.Command{Use: "voices", Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
		c, _, e := a.connection("create", true)
		if e != nil {
			return e
		}
		c.Organization = a.CreateOrganization
		if mine {
			voices, err := (api.Client{API: c}).MyVoices(cmd.Context())
			if err != nil {
				return err
			}
			return a.result(map[string]any{"voices": voices})
		}
		v, e := (api.Client{API: c}).Voices(cmd.Context())
		if e != nil {
			return e
		}
		return a.result(v)
	}}
	voices.Flags().BoolVar(&mine, "mine", false, "查询当前工作区已保存的参考音色")
	root.AddCommand(voices, a.audioCloneCommand())
	for _, kind := range []string{"speak", "transcribe"} {
		root.AddCommand(a.audioSubmitCommand(kind))
	}
	var kind, id, operation string
	var wait bool
	var timeout time.Duration
	status := &cobra.Command{Use: "status", Args: argsN(0), Short: "查询原任务，chargedAmount 为实扣算力，等待超时不改变服务端状态", RunE: func(cmd *cobra.Command, args []string) error {
		c, _, e := a.connection("create", true)
		if e != nil {
			return e
		}
		c.Organization = a.CreateOrganization
		k, j, e := audioTarget(operation, kind, id, a.Environment, c)
		if e != nil {
			return e
		}
		if !wait {
			v, e := (api.Client{API: c}).Get(cmd.Context(), k, j)
			if e != nil {
				return e
			}
			return a.result(v)
		}
		if timeout <= 0 {
			return core.Invalid("等待时长须大于0")
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
		defer cancel()
		interval := 3 * time.Second
		for {
			deadline, _ := ctx.Deadline()
			if ctx.Err() != nil || !time.Now().Before(deadline) {
				return &core.Error{Type: "timeout", Message: "本地等待结束，保留原任务继续查询", Task: map[string]string{"kind": k, "id": j}}
			}
			v, e := (api.Client{API: c}).Get(ctx, k, j)
			if ctx.Err() != nil {
				return &core.Error{Type: "timeout", Message: "本地等待结束，保留原任务继续查询", Task: map[string]string{"kind": k, "id": j}}
			}
			if e != nil {
				ce := core.Classify(e)
				if !ce.Retryable && ce.Type != "network" {
					return e
				}
				if ce.RetryAfter > 0 {
					if int64(ce.RetryAfter) > int64(timeout/time.Second) {
						interval = timeout
					} else {
						interval = time.Duration(ce.RetryAfter) * time.Second
					}
				}
			} else {
				if v.Ready() {
					return a.result(v)
				}
				if !v.Pending() {
					kind := "invalid_response"
					message := "服务返回未知任务或资金状态，已停止等待，保留原任务"
					if v.State == "needs_review" || v.BillingState == "needs_review" {
						kind = "needs_review"
						message = "任务需要人工核实，保留原任务，不重新提交"
					} else if v.State == "failed" {
						kind = "task_failed"
						message = "任务执行失败；资金状态请以原任务为准"
					}
					return &core.Error{Type: kind, Message: message, Task: v}
				}
			}
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return &core.Error{Type: "timeout", Message: "本地等待结束；请查询原任务"}
			case <-timer.C:
			}
		}
	}}
	audioTargetFlags(status, &kind, &id, &operation)
	status.Flags().BoolVar(&wait, "wait", false, "等待成功且结算完成")
	status.Flags().DurationVar(&timeout, "wait-timeout", 5*time.Minute, "本地等待上限")
	root.AddCommand(status)
	var dk, di, dop, output, format string
	dl := &cobra.Command{Use: "download", Args: argsN(0), Short: "重新查询原任务后下载音频或导出字幕，不覆盖文件", RunE: func(cmd *cobra.Command, args []string) error {
		if output == "" {
			return core.Invalid("须指定--output")
		}
		c, _, e := a.connection("create", true)
		if e != nil {
			return e
		}
		c.Organization = a.CreateOrganization
		k, j, e := audioTarget(dop, dk, di, a.Environment, c)
		if e != nil {
			return e
		}
		v, e := (api.Client{API: c}).Get(cmd.Context(), k, j)
		if e != nil {
			return e
		}
		if !v.Ready() {
			return core.Fail("conflict", "任务未成功结算，不能下载")
		}
		if format == "audio" {
			if k != "speak" || v.URL == "" {
				return core.Invalid("仅配音任务提供音频下载；转写请使用txt/srt/vtt")
			}
			r, e := download.Save(cmd.Context(), download.Client(), v.URL, output)
			if e != nil {
				return e
			}
			return a.result(r)
		}
		b, e := local.Export(v.Subtitle, format)
		if e != nil {
			return e
		}
		if e = local.SaveOutput(output, b); e != nil {
			return e
		}
		abs, _ := filepath.Abs(output)
		return a.result(map[string]any{"path": abs, "bytes": len(b)})
	}}
	audioTargetFlags(dl, &dk, &di, &dop)
	dl.Flags().StringVar(&output, "output", "", "输出文件路径")
	dl.Flags().StringVar(&format, "format", "audio", "audio、txt、srt或vtt")
	root.AddCommand(dl)
	var hk string
	var offset int
	history := &cobra.Command{Use: "history", Short: "查询配音或转写历史，chargedAmount 为实扣算力", Args: argsN(0), RunE: func(cmd *cobra.Command, args []string) error {
		c, _, e := a.connection("create", true)
		if e != nil {
			return e
		}
		c.Organization = a.CreateOrganization
		v, e := (api.Client{API: c}).History(cmd.Context(), hk, offset)
		if e != nil {
			return e
		}
		return a.result(v)
	}}
	history.Flags().StringVar(&hk, "kind", "speak", "speak或transcribe")
	history.Flags().IntVar(&offset, "offset", 0, "配音或转写历史偏移，使用上一页 next")
	root.AddCommand(history)
	return root
}
func audioTargetFlags(cmd *cobra.Command, kind, id, op *string) {
	cmd.Flags().StringVar(kind, "kind", "", "speak或transcribe，与--id一起使用")
	cmd.Flags().StringVar(id, "id", "", "服务端原任务ID")
	cmd.Flags().StringVar(op, "operation", "", "本地操作ID，与--kind/--id互斥")
}
func audioTarget(op, kind, id, env string, c *core.Client) (string, string, error) {
	if op != "" {
		if kind != "" || id != "" {
			return "", "", core.Invalid("--operation不能与--kind/--id同时使用")
		}
		o, e := local.Load(op, env, c.Origin)
		if e != nil {
			return "", "", e
		}
		if c.Organization != "" && c.Organization != o.Organization {
			return "", "", core.Invalid("工作区与原操作不一致")
		}
		c.Organization = o.Organization
		if o.JobID == "" {
			return "", "", core.Fail("outcome_unknown", "尚未保存任务ID；使用原提交命令--resume恢复")
		}
		return o.Kind, o.JobID, nil
	}
	if _, e := api.Route(kind); e != nil {
		return "", "", e
	}
	if id == "" {
		return "", "", core.Invalid("须指定--operation或--kind与--id")
	}
	return kind, id, nil
}
func (a *App) audioSubmitCommand(kind string) *cobra.Command {
	var text, textFile, voice, model, file, resume string
	var rate int
	var dry bool
	cmd := &cobra.Command{Use: kind, Args: argsN(0), Short: map[string]string{"speak": "提交配音；生成前保存原请求及幂等键", "transcribe": "提交本地音频或视频转写；视频需ffmpeg"}[kind]}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		c, _, e := a.connection("create", !dry)
		if e != nil {
			return e
		}
		c.Organization = a.CreateOrganization
		var o local.Operation
		if resume != "" {
			for _, f := range []string{"text", "text-file", "voice", "model", "speech-rate", "file"} {
				if cmd.Flags().Changed(f) {
					return core.Invalid("恢复时不能传入新素材或参数")
				}
			}
			if dry {
				return core.Invalid("--resume不能与--dry-run一起使用")
			}
			o, e = local.Load(resume, a.Environment, c.Origin)
			if e != nil {
				return e
			}
			if c.Organization != "" && c.Organization != o.Organization {
				return core.Invalid("工作区与原操作不一致")
			}
			c.Organization = o.Organization
			if o.Kind != kind {
				return core.Invalid("操作类型与命令不一致")
			}
		} else {
			o, e = local.New(a.Environment, c.Origin, kind)
			o.Organization = c.Organization
			if e != nil {
				return e
			}
			if kind == "speak" {
				if textFile != "" {
					if text != "" {
						return core.Invalid("--text与--text-file互斥")
					}
					f, e := os.Open(textFile)
					if e != nil {
						return core.Invalid("无法读取文案文件")
					}
					b, e := readLimited(f, api.MaxRequestBytes)
					f.Close()
					if e != nil {
						return e
					}
					text = string(b)
				}
				if model == "" {
					return core.Invalid("--model 不能为空")
				}
				o.Input = api.Input{Model: model, Text: strings.TrimSpace(text), Voice: voice, SpeechRate: rate}
				if e = api.Validate(o.Input); e != nil {
					return e
				}
			} else {
				if file == "" {
					return core.Invalid("须指定--file本地路径")
				}
			}
			if dry {
				return a.result(map[string]any{"dry_run": true, "kind": kind, "input": o.Input, "file": file, "origin": c.Origin, "submits": false})
			}
			if kind == "transcribe" {
				if e = local.Prepare(cmd.Context(), &o, file); e != nil {
					return e
				}
			}
			if e = o.Save(); e != nil {
				return e
			}
		}
		lock, e := local.Lock(o.ID)
		if e != nil {
			return e
		}
		defer lock.Close()
		// Reload after locking: another process may have accepted the same request.
		o, e = local.Load(o.ID, a.Environment, c.Origin)
		if e != nil {
			return e
		}
		if c.Organization != "" && c.Organization != o.Organization {
			return core.Invalid("工作区与原操作不一致")
		}
		c.Organization = o.Organization
		if o.JobID != "" {
			return a.result(map[string]any{"operation": o.ID, "kind": kind, "id": o.JobID, "submitted": false, "state": "accepted"})
		}
		if kind == "transcribe" {
			if e = o.CheckFiles(); e != nil {
				return e
			}
		}
		if kind == "speak" && o.Maximum == 0 && o.State == "prepared" {
			preview, err := (api.Client{API: c}).Preview(cmd.Context(), o.Input)
			if err != nil {
				return err
			}
			if a.JSON {
				_ = json.NewEncoder(a.Err).Encode(map[string]any{"event": "billing_preview", "preview": preview})
			} else {
				fmt.Fprintf(a.Err, "工作区 %s · 可用 %s 算力 · 预计 %.1f，最多预占 %.1f 算力\n", preview.Organization, preview.Available, preview.Expected, preview.Maximum)
			}
			o.Maximum = preview.Maximum
		}
		o.State = "unknown"
		if e = o.Save(); e != nil {
			return e
		}
		var jobID string
		if kind == "speak" {
			jobID, e = (api.Client{API: c}).Speak(cmd.Context(), o.Input, o.Key, o.Maximum)
		} else {
			var b []byte
			b, e = local.ReadUpload(o.Upload)
			if e == nil {
				sum := sha256.Sum256(b)
				if hex.EncodeToString(sum[:]) != o.UploadHash {
					return core.Fail("conflict", "待上传音频已变化，停止提交")
				}
				if e = o.CheckFiles(); e != nil {
					return e
				}
				jobID, e = (api.Client{API: c}).Transcribe(cmd.Context(), filepath.Base(o.Upload), b, o.Key)
			}
		}
		if e != nil {
			ce := *core.Classify(e)
			ce.OperationID = o.ID
			envFlag := ""
			if a.Environment != "production" {
				envFlag = " --env " + a.Environment
			}
			ce.Hint += " 使用 lingtu audio " + kind + " --resume " + o.ID + envFlag + " 显式恢复原请求；不要新建操作"
			return &ce
		}
		o.JobID = jobID
		o.State = "accepted"
		if e = o.Save(); e != nil {
			return &core.Error{Type: "outcome_unknown", OperationID: o.ID, Message: "服务已受理但本地保存失败；保留任务ID查询", Task: map[string]string{"kind": kind, "id": jobID}}
		}
		if o.Upload != "" && o.Upload != o.Source {
			_ = os.Remove(o.Upload)
		}
		return a.result(map[string]any{"operation": o.ID, "kind": kind, "id": jobID, "submitted": true, "state": "accepted"})
	}
	cmd.Flags().StringVar(&resume, "resume", "", "显式恢复原操作，沿用原键和参数；已保存ID时不再次提交")
	cmd.Flags().BoolVar(&dry, "dry-run", false, "仅校验参数并预览，不提交或提取音轨")
	if kind == "speak" {
		cmd.Flags().StringVar(&text, "text", "", "配音文案")
		cmd.Flags().StringVar(&textFile, "text-file", "", "UTF-8文案文件")
		cmd.Flags().StringVar(&voice, "voice", "", "真实公共音色name或本人私有音色标识")
		cmd.Flags().StringVar(&model, "model", api.DefaultModel, "配音模型 default（豆包配音 1.0）、doubao-audio-1.5（豆包配音 1.5）、qwen-audio-1.7（千问配音 1.7）")
		cmd.Flags().IntVar(&rate, "speech-rate", 0, "语速 -50～100，千问配音 1.7 仅支持 0")
	} else {
		cmd.Flags().StringVar(&file, "file", "", "本地音频或视频")
	}
	return cmd
}
