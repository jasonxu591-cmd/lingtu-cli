package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"

	local "github.com/jasonxu591-cmd/lingtu-cli/internal/audio"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	api "github.com/jasonxu591-cmd/lingtu-cli/internal/systems/audio"
	"github.com/spf13/cobra"
)

func (a *App) audioCloneCommand() *cobra.Command {
	var file, resume string
	var in api.CloneInput
	var dry bool
	cmd := &cobra.Command{Use: "clone", Args: argsN(0), Short: "上传、裁剪并保存免费参考音色，不生成配音"}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		c, _, err := a.connection("create", !dry)
		if err != nil {
			return err
		}
		c.Organization = a.CreateOrganization
		var o local.Operation
		if resume != "" {
			if dry {
				return core.Invalid("--resume不能与--dry-run组合")
			}
			for _, flag := range []string{"file", "name", "description", "start-ms", "end-ms"} {
				if cmd.Flags().Changed(flag) {
					return core.Invalid("恢复时不能更换素材或参数")
				}
			}
			o, err = local.Load(resume, a.Environment, c.Origin)
			if err != nil {
				return err
			}
			if c.Organization != "" && c.Organization != o.Organization {
				return core.Invalid("工作区与原操作不一致")
			}
			c.Organization = o.Organization
			if o.Kind != "clone" {
				return core.Invalid("操作类型不是clone")
			}
		} else {
			in.Name = strings.TrimSpace(in.Name)
			in.Description = strings.TrimSpace(in.Description)
			if err = api.ValidateClone(in); err != nil {
				return err
			}
			if file == "" || !cmd.Flags().Changed("end-ms") {
				return core.Invalid("须指定--file、--name、--end-ms，可使用--start-ms选择片段")
			}
			abs, e := filepath.Abs(file)
			if e != nil {
				return core.Invalid("素材路径无效")
			}
			switch strings.ToLower(filepath.Ext(abs)) {
			case ".mp3", ".wav", ".m4a":
			default:
				return core.Invalid("参考录音仅支持MP3、PCM WAV、AAC/ALAC M4A，真实格式及时长由服务端校验")
			}
			data, e := local.ReadUpload(abs)
			if e != nil {
				return e
			}
			sum := sha256.Sum256(data)
			if dry {
				return a.result(map[string]any{"dry_run": true, "kind": "clone", "input": in, "file": abs, "origin": c.Origin, "submits": false, "server_audio_validation": false})
			}
			o, err = local.New(a.Environment, c.Origin, "clone")
			o.Organization = c.Organization
			if err != nil {
				return err
			}
			o.Clone = &in
			o.Source = abs
			o.Upload = abs
			o.SourceHash = hex.EncodeToString(sum[:])
			o.UploadHash = o.SourceHash
			if err = o.Save(); err != nil {
				return err
			}
		}
		lock, err := local.Lock(o.ID)
		if err != nil {
			return err
		}
		defer lock.Close()
		o, err = local.Load(o.ID, a.Environment, c.Origin)
		if err != nil {
			return err
		}
		if c.Organization != "" && c.Organization != o.Organization {
			return core.Invalid("工作区与原操作不一致")
		}
		c.Organization = o.Organization
		failure := func(e error) error {
			ce := *core.Classify(e)
			ce.OperationID = o.ID
			ce.Hint += " 保留原操作；使用 lingtu audio clone --resume " + o.ID + " --env " + a.Environment + " 显式恢复。上传/裁剪结果不明确时不会重发；请先核实，临时素材24小时后过期。"
			return &ce
		}
		if o.Clone == nil {
			return failure(core.Fail("conflict", "克隆操作缺少原参数"))
		}
		if err = api.ValidateClone(*o.Clone); err != nil {
			return failure(err)
		}
		result := func() error {
			return a.result(map[string]any{"operation": o.ID, "kind": "clone", "state": "saved", "voice": o.Voice, "generates_speech": false})
		}
		if o.Voice != nil {
			if !api.ValidPrivateVoice(*o.Voice) {
				return failure(core.Fail("conflict", "已保存音色信息损坏"))
			}
			return result()
		}
		client := api.Client{API: c}
		if o.State == "upload_unknown" || o.State == "clip_unknown" {
			return failure(core.Fail("outcome_unknown", "上次上传或裁剪结果不明确，缺少可安全恢复的ID；停止重复请求"))
		}
		if o.VoiceUpload == nil {
			if o.State != "prepared" {
				return failure(core.Fail("conflict", "上传阶段状态损坏"))
			}
			if err = o.CheckFiles(); err != nil {
				return failure(err)
			}
			data, e := local.ReadUpload(o.Upload)
			if e != nil {
				return failure(e)
			}
			sum := sha256.Sum256(data)
			if hex.EncodeToString(sum[:]) != o.UploadHash {
				return failure(core.Fail("conflict", "素材已变化，停止上传"))
			}
			o.State = "upload_unknown"
			if err = o.Save(); err != nil {
				return failure(err)
			}
			upload, e := client.UploadVoice(cmd.Context(), filepath.Base(o.Upload), data)
			if e != nil {
				return failure(e)
			}
			o.VoiceUpload = &upload
			o.State = "uploaded"
			if err = o.Save(); err != nil {
				return failure(err)
			}
		}
		if float64(o.Clone.EndMS) > o.VoiceUpload.Duration*1000 {
			return failure(core.Invalid("片段终点超过服务端检测的录音时长；请重新指定范围"))
		}
		if o.VoiceClip == nil {
			if o.State != "uploaded" {
				return failure(core.Fail("conflict", "裁剪阶段状态损坏"))
			}
			o.State = "clip_unknown"
			if err = o.Save(); err != nil {
				return failure(err)
			}
			clip, e := client.ClipVoice(cmd.Context(), o.VoiceUpload.ID, *o.Clone)
			if e != nil {
				return failure(e)
			}
			o.VoiceClip = &clip
			o.State = "clipped"
			if err = o.Save(); err != nil {
				return failure(err)
			}
		}
		if o.State != "clipped" && o.State != "create_unknown" {
			return failure(core.Fail("conflict", "保存阶段状态损坏"))
		}
		o.State = "create_unknown"
		if err = o.Save(); err != nil {
			return failure(err)
		}
		voice, e := client.CreateVoice(cmd.Context(), o.VoiceClip.ID, *o.Clone, o.Key)
		if e != nil {
			return failure(e)
		}
		o.Voice = &voice
		o.State = "saved"
		if err = o.Save(); err != nil {
			return &core.Error{Type: "outcome_unknown", OperationID: o.ID, Message: "音色已保存但本地写入失败；使用原操作恢复", Task: map[string]string{"voice": voice.Name}}
		}
		return result()
	}
	cmd.Flags().StringVar(&file, "file", "", "本地MP3/WAV/M4A参考录音，最大50 MiB、最长300秒")
	cmd.Flags().StringVar(&in.Name, "name", "", "音色名称，1～30个字符")
	cmd.Flags().StringVar(&in.Description, "description", "", "介绍，最多100个字符；省略使用服务端模板")
	cmd.Flags().IntVar(&in.StartMS, "start-ms", 0, "片段起点，整数毫秒")
	cmd.Flags().IntVar(&in.EndMS, "end-ms", 0, "片段终点，整数毫秒；须明确选择1～30秒")
	cmd.Flags().StringVar(&resume, "resume", "", "恢复原操作；不重发未知结果的上传/裁剪")
	cmd.Flags().BoolVar(&dry, "dry-run", false, "仅检查本地参数和文件大小，不上传或校验实际音频")
	return cmd
}
