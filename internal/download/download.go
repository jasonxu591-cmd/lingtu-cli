package download

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

const MaxSize int64 = 4 << 30

func PublicIP(ip net.IP) bool {
	return ip != nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() && !ip.Equal(net.ParseIP("169.254.169.254"))
}
func URL(raw string) error {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return core.Invalid("下载地址必须为无凭证的 HTTPS URL")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && !PublicIP(ip) {
		return core.Invalid("下载地址不能指向内网")
	}
	return nil
}
func PublicAddresses(ctx context.Context, host string) ([]net.IPAddr, error) {
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		failure := core.Fail("network", "文件域名解析失败")
		core.DescribeHTTPFailure(err, failure)
		return nil, failure
	}
	if len(ips) == 0 {
		return nil, core.Fail("network", "文件域名无地址")
	}
	for _, v := range ips {
		if !PublicIP(v.IP) {
			return nil, &core.Error{Type: "network", Code: "HTTP_ADDRESS_BLOCKED", Message: "文件域名解析到内网地址"}
		}
	}
	return ips, nil
}
func Client() *http.Client {
	t := &http.Transport{DisableCompression: true, TLSHandshakeTimeout: 15 * time.Second, ResponseHeaderTimeout: 30 * time.Second, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, core.Fail("network", "下载地址无效")
		}
		ips, err := PublicAddresses(ctx, host)
		if err != nil {
			return nil, err
		}
		d := net.Dialer{Timeout: 15 * time.Second}
		return d.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
	}}
	return &http.Client{Transport: t, Timeout: 20 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return core.Fail("network", "下载重定向次数过多")
		}
		return URL(req.URL.String())
	}}
}

type Result struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

func Save(ctx context.Context, c *http.Client, raw, target string) (Result, error) {
	var out Result
	if err := URL(raw); err != nil {
		return out, err
	}
	return save(target, func(f *os.File) (int64, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
		if err != nil {
			return 0, core.Invalid("下载地址无效")
		}
		resp, err := c.Do(req)
		if err != nil {
			return 0, core.Fail("network", "下载失败，请重新查询任务以刷新链接")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return 0, core.Fail("download", "下载未成功；可重新执行下载命令刷新链接")
		}
		if resp.ContentLength > MaxSize {
			return 0, core.Fail("download", "文件超过 4 GiB 限制")
		}
		n, err := io.Copy(f, io.LimitReader(resp.Body, MaxSize+1))
		if err != nil || n > MaxSize || (resp.ContentLength >= 0 && n != resp.ContentLength) {
			return 0, core.Fail("download", "文件未完整下载，未保存为最终文件")
		}
		return n, nil
	})
}

func SaveBytes(data []byte, target string) (Result, error) {
	if len(data) == 0 {
		return Result{}, core.Invalid("文件不能为空")
	}
	return save(target, func(f *os.File) (int64, error) {
		n, err := f.Write(data)
		if err != nil || n != len(data) {
			return 0, core.Fail("download", "无法写入完整文件")
		}
		return int64(n), nil
	})
}

func save(target string, write func(*os.File) (int64, error)) (Result, error) {
	var out Result
	if target == "" {
		return out, core.Invalid("必须提供输出路径")
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return out, core.Invalid("输出路径无效")
	}
	if _, err := os.Lstat(abs); err == nil {
		return out, core.Fail("conflict", "目标文件已存在；请指定其他路径")
	} else if !os.IsNotExist(err) {
		return out, core.Fail("config", "无法检查目标路径")
	}
	f, err := os.CreateTemp(filepath.Dir(abs), ".lingtu-download-*")
	if err != nil {
		return out, core.Fail("config", "无法创建下载临时文件")
	}
	defer os.Remove(f.Name())
	defer f.Close()
	n, err := write(f)
	if err != nil {
		return out, err
	}
	if err = f.Sync(); err != nil {
		return out, core.Fail("download", "无法同步下载文件")
	}
	if err = f.Close(); err != nil {
		return out, core.Fail("download", "无法保存下载文件")
	}
	// Link is atomic and cannot replace a concurrently created file.
	if err = os.Link(f.Name(), abs); err != nil {
		return out, core.Fail("conflict", "无法发布下载文件，目标可能已存在")
	}
	return Result{Path: abs, Bytes: n}, nil
}
