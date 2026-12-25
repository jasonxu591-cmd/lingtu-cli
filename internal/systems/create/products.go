package create

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

type ProductInput struct {
	Name          string `json:"name"`
	Description   string `json:"description,omitempty"`
	Audience      string `json:"audience,omitempty"`
	SellingPoints string `json:"sellingPoints,omitempty"`
}

func ValidateProductInput(in ProductInput) error {
	for _, v := range []struct {
		s   string
		max int
	}{{in.Name, 200}, {in.Description, 10000}, {in.Audience, 5000}, {in.SellingPoints, 10000}} {
		if !utf8.ValidString(v.s) || jsLength(v.s) > v.max {
			return core.Invalid("产品字段无效或超过接口长度限制")
		}
	}
	if strings.TrimSpace(in.Name) == "" {
		return core.Invalid("产品名称不能为空")
	}
	return nil
}

func (c *Client) Products(ctx context.Context, id string) (json.RawMessage, error) {
	path := "/api/products"
	if id != "" {
		if err := ValidateID(id); err != nil {
			return nil, err
		}
		path += "/" + id
	}
	var out json.RawMessage
	err := c.HTTP.JSON(ctx, "GET", path, nil, &out)
	return out, err
}
func (c *Client) CreateProduct(ctx context.Context, in ProductInput) (json.RawMessage, error) {
	if err := ValidateProductInput(in); err != nil {
		return nil, err
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := c.HTTP.JSON(ctx, "POST", "/api/products", in, &out); err != nil {
		return nil, err
	}
	if !safeID.MatchString(out.ID) {
		return nil, core.Fail("outcome_unknown", "创建产品响应无效；先查询产品列表，不自动重建")
	}
	data, _ := json.Marshal(out)
	return data, nil
}
func (c *Client) UploadProductImage(ctx context.Context, id, name string, data []byte) (json.RawMessage, error) {
	if err := ValidateID(id); err != nil {
		return nil, err
	}
	var out struct {
		ID         string          `json:"id"`
		Title      string          `json:"title"`
		ImageURL   string          `json:"imageUrl"`
		UploadedBy json.RawMessage `json:"uploadedBy"`
		UploadedAt string          `json:"uploadedAt"`
	}
	if err := c.HTTP.MultipartFile(ctx, "/api/products/"+id+"/images", name, data, &out); err != nil {
		return nil, err
	}
	path, query, scoped := strings.Cut(out.ImageURL, "?")
	org, hasOrg := strings.CutPrefix(query, "organizationId=")
	validScope := !scoped || (hasOrg && ValidOrganization(org) && (c.HTTP.Organization == "" || org == c.HTTP.Organization))
	if !safeID.MatchString(out.ID) || path != "/api/products/"+id+"/images/"+out.ID || !validScope {
		return nil, core.Fail("outcome_unknown", "上传产品图片响应无效；先查询产品详情，不自动重传")
	}
	result, _ := json.Marshal(out)
	return result, nil
}

// ProductReferenceURL is temporary access to one private image, not a permanent asset URL.
type ProductReferenceURL struct {
	URL       string `json:"url"`
	ExpiresIn int    `json:"expiresIn"`
	ExpiresAt string `json:"expiresAt"`
}

func (c *Client) ProductImageReferenceURL(ctx context.Context, productID, materialID string) (ProductReferenceURL, error) {
	var out ProductReferenceURL
	for _, id := range []string{productID, materialID} {
		if err := ValidateID(id); err != nil {
			return out, err
		}
	}
	if err := c.HTTP.JSON(ctx, "POST", "/api/products/"+productID+"/images/"+materialID+"/reference-url", nil, &out); err != nil {
		return out, err
	}
	return ValidateProductReference(out)
}

func ValidateProductReference(out ProductReferenceURL) (ProductReferenceURL, error) {
	u, err := url.Parse(out.URL)
	expires, expiryErr := time.Parse(time.RFC3339, out.ExpiresAt)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || out.ExpiresIn != 3600 || expiryErr != nil || !expires.After(time.Now()) {
		return ProductReferenceURL{}, core.Fail("invalid_response", "产品参考链接或有效期无效；未提交生图任务")
	}
	return out, nil
}

type ProductDocument struct {
	Title    string `json:"title,omitempty"`
	Body     string `json:"body"`
	Revision int    `json:"revision"`
}

func (c *Client) ReadProductDocument(ctx context.Context, id string) (string, error) {
	if err := ValidateID(id); err != nil {
		return "", err
	}
	return c.HTTP.TextHeaders(ctx, "GET", "/api/products/"+id+"/document", nil)
}

func (c *Client) SaveProductDocument(ctx context.Context, id, body string, revision int) (ProductDocument, error) {
	var result ProductDocument
	if err := ValidateID(id); err != nil {
		return result, err
	}
	if revision < 0 || revision >= math.MaxInt32 || !utf8.ValidString(body) || jsLength(body) > 30000 {
		return result, core.Invalid("文档须为不超过 30000 字符的 UTF-8 文本，并提供有效 revision")
	}
	input := ProductDocument{Body: body, Revision: revision}
	data, err := json.Marshal(input)
	if err != nil || len(data) > 200000 {
		return result, core.Invalid("文档请求超过 200000 字节限制")
	}
	if err := c.HTTP.JSON(ctx, "PATCH", "/api/products/"+id+"/document", json.RawMessage(data), &result); err != nil {
		if failure := core.Classify(err); failure.Type == "conflict" {
			failure.Hint = "请重新读取产品详情的 document.revision，核对文档后再保存"
		}
		return result, err
	}
	if result.Revision != revision+1 {
		return result, core.Fail("outcome_unknown", "文档版本响应有误，请先读取产品详情核对")
	}
	return result, nil
}

func (c *Client) DownloadProductImage(ctx context.Context, productID, imageID string) ([]byte, error) {
	return c.privateMedia(ctx, "/api/products/", productID, "/images/", imageID, 10<<20, false)
}
