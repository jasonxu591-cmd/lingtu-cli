package cli

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
	"github.com/jasonxu591-cmd/lingtu-cli/internal/systems/create"
	"github.com/spf13/cobra"
)

var hallID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,191}$`)
var hallRequest = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)

const hallPath = "/api/agent/covers/hall"

type hallInfo struct {
	AccountID       int64    `json:"accountId"`
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	CoverLanguage   string   `json:"coverLanguage,omitempty"`
	CoverDirections []string `json:"coverDirections,omitempty"`
	SellingPoints   string   `json:"sellingPoints"`
	Document        string   `json:"document,omitempty"`
	SuggestedCount  int      `json:"suggestedCount"`
	Images          []string `json:"images"`
	CreatorGrant    string   `json:"creatorGrant"`
	ImageGrant      string   `json:"imageGrant"`
}

// Bind the local product to the current creator, origin, grant and reference set.
// Only a fingerprint leaves the CLI. Never persist the service grants.
func (p hallInfo) binding(origin string) string {
	p.SuggestedCount = 0
	p.CoverLanguage = ""
	p.CoverDirections = nil // Temporary preferences do not change the product or reference set.
	raw, _ := json.Marshal(p)
	hash := sha256.Sum256(append(raw, origin...))
	return hex.EncodeToString(hash[:])
}

func (a *App) hallDetail(cmd *cobra.Command, id string) (*core.Client, hallInfo, error) {
	var p hallInfo
	if !hallID.MatchString(id) || a.CreateOrganization != "" {
		return nil, p, core.Invalid("请使用个人身份及有效商品编号")
	}
	c, _, err := a.connection("create", true)
	if err != nil {
		return nil, p, err
	}
	if err = c.JSON(cmd.Context(), "GET", "/api/agent/creator-hall?productId="+id, nil, &p); err != nil {
		return nil, p, err
	}
	if p.AccountID < 1 || p.ID != id || p.Name == "" || p.ImageGrant == "" || p.CreatorGrant == "" {
		return nil, p, core.Fail("invalid_response", "商品信息不完整")
	}
	return c, p, nil
}

func hallMedia(cmd *cobra.Command, c *core.Client, p hallInfo, image string) ([]byte, error) {
	if !hallID.MatchString(image) {
		return nil, core.Fail("invalid_response", "参考图编号无效")
	}
	data, mime, err := c.Media(cmd.Context(), hallPath+"/"+p.ID+"/"+image+"?grant="+url.QueryEscape(p.ImageGrant), 10<<20)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(mime, "image/") {
		return nil, core.Fail("invalid_response", "参考图格式无效")
	}
	return data, nil
}

func (a *App) hallProduct() *cobra.Command {
	var dir, reference, binding string
	var imageNumber int
	var accountID int64
	cmd := &cobra.Command{Use: "product ID", Short: "读取完整商品档案（document），可下载参考图到新的专用目录", Args: argsN(1), RunE: func(cmd *cobra.Command, args []string) error {
		c, p, err := a.hallDetail(cmd, args[0])
		if err != nil {
			return err
		}
		if cmd.Flags().Changed("reference-sha256") || cmd.Flags().Changed("binding") {
			if cmd.Flags().Changed("image") || cmd.Flags().Changed("output-dir") || accountID != p.AccountID || binding != p.binding(c.Origin) || p.SuggestedCount < 1 || !regexp.MustCompile("^[a-f0-9]{64}$").MatchString(reference) {
				return core.Invalid("请核对创作人、商品版本、可投数量和参考图指纹")
			}
			var out create.ProductReferenceURL
			if err := c.JSON(cmd.Context(), "POST", hallPath+"/"+p.ID+"/reference-url", map[string]string{"grant": p.ImageGrant, "sha256": reference}, &out); err != nil {
				return err
			}
			ref, err := create.ValidateProductReference(out)
			if err != nil {
				return err
			}
			return a.result(ref)
		}
		if cmd.Flags().Changed("image") {
			if dir != "" || imageNumber < 1 || imageNumber > len(p.Images) || accountID != p.AccountID {
				return core.Invalid("请刷新商品及创作人信息")
			}
			data, err := hallMedia(cmd, c, p, p.Images[imageNumber-1])
			if err != nil {
				return err
			}
			return a.result(map[string]any{"image": data})
		}
		if dir != "" {
			if p.SuggestedCount < 1 || len(p.Images) == 0 {
				return core.Invalid("商品暂时没有可投名额或参考图")
			}
			if err = os.Mkdir(dir, 0700); err != nil {
				return core.Invalid("请指定一个尚不存在的参考图目录")
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				return core.Invalid("无法打开参考图目录")
			}
			defer root.Close()
			for i, image := range p.Images {
				data, err := hallMedia(cmd, c, p, image)
				if err != nil {
					return err
				}
				file, err := root.OpenFile(fmt.Sprintf("%d.img", i), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				if err != nil {
					return core.Invalid("无法创建参考图")
				}
				_, err = file.Write(data)
				closeErr := file.Close()
				if err != nil || closeErr != nil {
					return core.Invalid("无法保存参考图")
				}
			}
		}
		return a.result(map[string]any{"accountId": p.AccountID, "id": p.ID, "name": p.Name, "description": p.Description, "sellingPoints": p.SellingPoints, "document": p.Document, "coverLanguage": p.CoverLanguage, "coverDirections": p.CoverDirections, "suggestedCount": p.SuggestedCount, "imageCount": len(p.Images), "binding": p.binding(c.Origin)})
	}}
	cmd.Flags().StringVar(&reference, "reference-sha256", "", "按商家原图 SHA-256 获取本商品封面用的限时链接，需指定 --account-id 和 --binding")
	cmd.Flags().StringVar(&binding, "binding", "", "本地导入时的商品绑定指纹")
	cmd.Flags().IntVar(&imageNumber, "image", 0, "只预览第几张素材，从 1 开始，需指定 --account-id")
	cmd.Flags().Int64Var(&accountID, "account-id", 0, "核对任务广场的创作人账号")
	cmd.Flags().StringVar(&dir, "output-dir", "", "仅用于该商品创作，请勿外传")
	return cmd
}

func (a *App) hallSubmit() *cobra.Command {
	var confirm bool
	cmd := &cobra.Command{Use: "submit ID", Short: "从标准输入读取已确认的封面并投稿", Args: argsN(1), RunE: func(cmd *cobra.Command, args []string) error {
		if !confirm {
			return core.Invalid("请先确认成稿并指定 --confirm")
		}
		var in struct {
			Binding   string   `json:"binding"`
			RequestID string   `json:"requestId"`
			Images    []string `json:"images"`
		}
		raw, err := readLimited(a.In, 24<<20)
		if err != nil {
			return err
		}
		if json.Unmarshal(raw, &in) != nil || !hallRequest.MatchString(in.RequestID) || len(in.Images) < 1 || len(in.Images) > 32 {
			return core.Invalid("请提供投稿编号、商品绑定和已确认的封面")
		}
		total := 0
		for _, image := range in.Images {
			data, err := base64.StdEncoding.DecodeString(image)
			total += len(data)
			if err != nil || len(data) == 0 || len(data) > 4<<20 || total > 16<<20 {
				return core.Invalid("请检查图片编码，单张限 4 MB，合计限 16 MB")
			}
		}
		c, p, err := a.hallDetail(cmd, args[0])
		if err != nil {
			return err
		}
		if p.binding(c.Origin) != in.Binding {
			return core.Fail("conflict", "商品资料或授权已变化，请重新导入")
		}
		if len(in.Images) > p.SuggestedCount {
			return core.Fail("conflict", "剩余可投数量不足，请重新选择")
		}
		var receipt struct {
			ID string `json:"id"`
		}
		err = c.JSON(cmd.Context(), "POST", hallPath, map[string]any{"requestId": in.RequestID, "productId": p.ID, "creatorGrant": p.CreatorGrant, "images": in.Images}, &receipt)
		if err != nil {
			return err
		}
		if !hallID.MatchString(receipt.ID) {
			return core.Fail("invalid_response", "投稿结果待核实")
		}
		return a.result(receipt)
	}}
	cmd.Flags().BoolVar(&confirm, "confirm", false, "确认仅提交所选成稿")
	return cmd
}

func (a *App) hallReceipt() *cobra.Command {
	return &cobra.Command{Use: "receipt REQUEST_ID", Short: "核对当前创作人的投稿回执", Args: argsN(1), RunE: func(cmd *cobra.Command, args []string) error {
		if !hallRequest.MatchString(args[0]) || a.CreateOrganization != "" {
			return core.Invalid("请提供个人投稿编号")
		}
		c, _, err := a.connection("create", true)
		if err != nil {
			return err
		}
		var out struct {
			ID    string `json:"id"`
			Found *bool  `json:"found"`
		}
		if err = c.JSON(cmd.Context(), "GET", "/api/agent/creator-hall?requestId="+args[0], nil, &out); err != nil {
			return err
		}
		if out.Found == nil || (*out.Found && !hallID.MatchString(out.ID)) {
			return core.Fail("invalid_response", "无法确认回执")
		}
		return a.result(out)
	}}
}
