package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/config"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/maintenance"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/tasks"
	"github.com/spf13/cobra"
)

var imageBatchCapability = Capability{Name: "inspiration-image-batch", System: "create"}

const maxImageBatchRequest = 1_000_000

func (a *App) imageBatchCommands() *cobra.Command {
	root := &cobra.Command{Use: "batches", Short: "服务端图片任务组，最多 20 项；保留原批次继续"}
	var file, resolution string
	prepare := &cobra.Command{Use: "prepare", Args: argsN(0), Short: "只在本机保存批次输入、工作区和引用", RunE: func(cmd *cobra.Command, _ []string) (runErr error) {
		data, err := readFile(file, maxImageBatchRequest)
		if err != nil {
			return err
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		var request create.ImageBatchRequest
		if dec.Decode(&request) != nil || dec.Decode(new(any)) != io.EOF ||
			!create.ValidCreationID(request.RequestID) || len(request.Items) < 1 || len(request.Items) > 20 {
			return core.Invalid("批次 JSON 须包括 requestId UUID 和 1–20 个 items")
		}
		request.RequestID = strings.ToLower(request.RequestID)
		attempt := imageAttempt{Operation: "batch_prepare", Stage: "validation"}
		defer func() { a.finishImage(request.RequestID, attempt, &runErr) }()
		for _, item := range request.Items {
			prompt, _ := item.Input["prompt"].(string)
			if strings.TrimSpace(prompt) == "" || !create.ValidBudget(item.MaxCredits) {
				return core.Invalid("每项需要图片 input、提示词和有效 maxCredits")
			}
			if err := applyImageResolution(item.Input, resolution, cmd.Flags().Changed("resolution")); err != nil {
				return err
			}
		}
		attempt.Stage = "workspace"
		c, system, err := a.connection("create", false)
		if err != nil {
			return err
		}
		org := system.Organization
		if a.CreateOrganization != "" {
			org = a.CreateOrganization
		}
		if !create.ValidOrganization(org) {
			return core.Invalid("先选择灵途代做工作区，或显式传 --organization")
		}
		ref := tasks.Reference{Environment: a.Environment, System: "create", Capability: imageBatchCapability.Name,
			Origin: c.Origin, Organization: org, ID: request.RequestID, Count: len(request.Items)}
		attempt.Stage = "local_index"
		dir, err := imageBatchDir(ref)
		if err != nil {
			return err
		}
		lock, err := maintenance.Lock(dir)
		if err != nil {
			return core.Fail("conflict", "批次正在本机使用")
		}
		defer lock.Close()
		path := filepath.Join(dir, "request.json")
		canonical, err := json.Marshal(request)
		if err != nil || len(canonical) > maxImageBatchRequest {
			return core.Invalid("批次请求无法编码或超过 1000000 字节")
		}
		old, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			if err := config.Atomic(path, canonical, 0600); err != nil {
				return err
			}
		} else if err != nil || !bytes.Equal(old, canonical) {
			return core.Fail("conflict", "该批次 UUID 已绑定其他输入；保留原批次引用")
		}
		refFile := filepath.Join(dir, "ref")
		binding := imageBatchBinding(ref, canonical)
		if oldRef, err := os.ReadFile(refFile); err == nil {
			if string(oldRef) != binding {
				return core.Fail("conflict", "该批次 UUID 已绑定另一工作区")
			}
		} else if !os.IsNotExist(err) {
			return core.Fail("config", "无法读取原批次引用")
		} else if err := config.Atomic(refFile, []byte(binding), 0600); err != nil {
			return err
		}
		if err = tasks.Save(ref); err != nil {
			return a.creationError(err, ref)
		}
		return a.result(map[string]any{"ref": ref.Encode(), "requestId": ref.ID})
	}}
	prepare.Flags().StringVar(&file, "request-file", "", "包含 requestId 与 items 的批次 JSON")
	prepare.Flags().StringVar(&resolution, "resolution", "1K", "统一分辨率；默认 1K")
	root.AddCommand(prepare)
	for _, op := range []string{"submit", "get", "continue", "recover"} {
		root.AddCommand(&cobra.Command{Use: op + " <batch-ref>", Args: argsN(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				ref, err := a.reference(imageBatchCapability, args[0])
				if err != nil {
					return err
				}
				if !create.ValidOrganization(ref.Organization) || !create.ValidCreationID(ref.ID) || ref.Count < 1 || ref.Count > 20 {
					return core.Invalid("图片批次引用的工作区、标识或数量无效")
				}
				return a.runImageBatch(cmd.Context(), ref, op)
			}})
	}
	return root
}

func imageBatchBinding(ref tasks.Reference, request []byte) string {
	sum := sha256.Sum256(request)
	return ref.Encode() + "\n" + hex.EncodeToString(sum[:])
}

func imageBatchDir(ref tasks.Reference) (string, error) {
	base, err := config.Dir()
	if err != nil {
		return "", err
	}
	// Key the journal independently of count so a changed plan cannot reuse the UUID.
	key := sha256.Sum256([]byte(ref.Environment + "\x00" + ref.Origin + "\x00" + ref.ID))
	dir := filepath.Join(base, "image-batches", hex.EncodeToString(key[:]))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", core.Fail("config", "无法创建图片批次档案")
	}
	return dir, nil
}

func originalImageBatch(dir string, ref tasks.Reference) (json.RawMessage, error) {
	request, err := readFile(filepath.Join(dir, "request.json"), maxImageBatchRequest)
	var saved create.ImageBatchRequest
	original, indexErr := os.ReadFile(filepath.Join(dir, "ref"))
	if err != nil || indexErr != nil || string(original) != imageBatchBinding(ref, request) ||
		json.Unmarshal(request, &saved) != nil || saved.RequestID != ref.ID || len(saved.Items) != ref.Count {
		return nil, core.Fail("config", "批次原始请求或引用不可用")
	}
	return request, nil
}

func (a *App) runImageBatch(ctx context.Context, ref tasks.Reference, operation string) (runErr error) {
	attempt := imageAttempt{Operation: "batch_" + operation, Stage: "workspace"}
	defer func() {
		if operation != "get" || runErr != nil {
			a.finishImage(ref.ID, attempt, &runErr)
		}
	}()
	c, err := a.ideaReferenceClient(ref)
	if err != nil {
		return a.creationError(err, ref)
	}
	attempt.Stage = "local_index"
	var request json.RawMessage
	var marker string
	if operation != "get" {
		dir, err := imageBatchDir(ref)
		if err != nil {
			return a.creationError(err, ref)
		}
		lock, err := maintenance.Lock(dir)
		if err != nil {
			return a.creationError(core.Fail("conflict", "批次正在本机使用"), ref)
		}
		defer lock.Close()
		if operation == "submit" {
			marker = filepath.Join(dir, "started")
			if previous, err := os.ReadFile(marker); err == nil {
				if binding, _, _ := strings.Cut(string(previous), "\n"); binding != ref.Encode() {
					return a.creationError(core.Fail("conflict", "批次已绑定另一工作区或参数"), ref)
				}
				operation = "get"
			} else if !os.IsNotExist(err) {
				return a.creationError(core.Fail("config", "无法读取批次提交记录"), ref)
			} else {
				request, err = originalImageBatch(dir, ref)
				if err != nil {
					return a.creationError(err, ref)
				}
				attempt.Stage = "catalog"
				var batch create.ImageBatchRequest
				if err := json.Unmarshal(request, &batch); err != nil {
					return a.creationError(err, ref)
				}
				inputs := make([]map[string]any, len(batch.Items))
				for i, item := range batch.Items {
					inputs[i] = item.Input
				}
				if err := resolveImageResolutions(ctx, c, inputs...); err != nil {
					return a.creationError(err, ref)
				}
				request, err = json.Marshal(batch)
				if err != nil {
					return a.creationError(err, ref)
				}
				attempt.Stage = "local_index"
				// Single-page recovery must reproduce the wire spelling even if the catalogue changes.
				started := ref.Encode()
				if len(inputs) == 1 {
					if res, _ := inputs[0]["resolution"].(string); imageKResolution.MatchString(res) {
						started += "\n" + res
					}
				}
				if err := config.Atomic(marker, []byte(started), 0600); err != nil {
					return a.creationError(err, ref)
				}
			}
		} else {
			// Recovery is registration-only. The workflow verifies child refs,
			// prompts and budgets before a separate, explicit continuation.
			if operation == "recover" {
				marker, markerErr := os.ReadFile(filepath.Join(dir, "started"))
				binding, spelling, recorded := strings.Cut(string(marker), "\n")
				if markerErr != nil || binding != ref.Encode() || ref.Count != 1 {
					return a.creationError(core.Fail("conflict", "原单页提交记录不匹配，已停止恢复"), ref)
				}
				request, err = originalImageBatch(dir, ref)
				if err != nil {
					return a.creationError(err, ref)
				}
				if recorded {
					var batch create.ImageBatchRequest
					if err := json.Unmarshal(request, &batch); err != nil {
						return a.creationError(err, ref)
					}
					original, _ := batch.Items[0].Input["resolution"].(string)
					if !imageKResolution.MatchString(spelling) || !strings.EqualFold(spelling, original) {
						return a.creationError(core.Fail("conflict", "批次分辨率与原请求不匹配"), ref)
					}
					batch.Items[0].Input["resolution"] = spelling
					request, err = json.Marshal(batch)
					if err != nil {
						return a.creationError(err, ref)
					}
				}
			}
			attempt.Stage = "query"
			current, err := c.ImageBatch(ctx, "get", ref.ID, nil)
			if operation == "recover" && err != nil && core.Classify(err).HTTPStatus == 404 {
				attempt.Stage = "recover"
				current, err = c.ImageBatch(ctx, "recover", ref.ID, request)
			}
			if err != nil {
				return a.creationError(err, ref)
			}
			if len(current.Items) != ref.Count {
				return a.creationError(core.Fail("invalid_response", "批次任务数量与原引用不一致"), ref)
			}
			pending := false
			for _, item := range current.Items {
				pending = pending || item.State == "pending" || item.Uncertain
			}
			if !pending || operation == "recover" {
				return a.imageBatchResult(ref, current)
			}
		}
	}
	attempt.Stage = operation
	out, err := c.ImageBatch(ctx, operation, ref.ID, request)
	if err != nil {
		// Only the batch admission gate can certify no handler ran. Keep the
		// marker on transport failures, generic 429s and every ambiguous response.
		failure := core.Classify(err)
		if operation == "submit" && failure.HTTPStatus == 429 && failure.UpstreamCode == "BATCH_RATE_LIMITED" {
			if removeErr := os.Remove(marker); removeErr != nil {
				return a.creationError(core.Fail("config", "无法更新限流记录，请核对原批次"), ref)
			}
		}
		return a.creationError(err, ref)
	}
	attempt.State = out.State
	if create.ValidCreationID(out.FailedItemID) {
		attempt.FailedItemID = out.FailedItemID
	}
	return a.imageBatchResult(ref, out)
}

func (a *App) imageBatchResult(ref tasks.Reference, batch create.ImageBatch) error {
	if len(batch.Items) != ref.Count {
		return a.creationError(core.Fail("invalid_response", "批次任务数量与原引用不一致"), ref)
	}
	childRefs := make([]string, len(batch.Items))
	for i, item := range batch.Items {
		child := ref
		child.Capability, child.ID, child.Count = inspirationCreation.Name, item.ID, 0
		childRefs[i] = child.Encode()
	}
	return a.result(map[string]any{"ref": ref.Encode(), "batch": batch, "taskRefs": childRefs})
}
