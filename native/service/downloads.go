package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Downloads read only the resolved loopback session. The gateway applies the
// source route and headers to each upstream playlist, segment and byte range.
func downloadResponse(ctx context.Context, target string, offset int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil || req.URL.Scheme != "http" || req.URL.Hostname() != "127.0.0.1" || req.URL.User != nil {
		return nil, errors.New("下载地址无效")
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, ResponseHeaderTimeout: 60 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("下载连接失败")
	}
	return resp, nil
}

func (a *application) downloadFrom(ctx context.Context, job *downloadJob, base, target string) (string, int64, error) {
	var offset int64
	if info, err := os.Stat(base + ".part"); err == nil {
		offset = info.Size()
	}
	resp, err := downloadResponse(ctx, target, offset)
	if err != nil {
		return "", 0, err
	}
	if offset > 0 && resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		resp.Body.Close()
		offset = 0
		resp, err = downloadResponse(ctx, target, 0)
		if err != nil {
			return "", 0, err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "", 0, fmt.Errorf("下载源返回 %d", resp.StatusCode)
	}
	reader := bufio.NewReader(resp.Body)
	header, _ := reader.Peek(7)
	if string(header) == "#EXTM3U" || strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "mpegurl") {
		_ = os.Remove(base + ".part")
		return a.downloadHLS(ctx, job, base, target, reader)
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	total := max(resp.ContentLength, 0)
	if resp.StatusCode == http.StatusPartialContent {
		var start, end int64
		n, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total)
		if err != nil || n != 3 || start != offset || end < start || total <= end || end != total-1 {
			return "", 0, errors.New("下载范围无效")
		}
		if offset > 0 {
			flags = os.O_WRONLY | os.O_APPEND
		}
	} else {
		offset = 0
	}
	if err := a.checkDownloadSpace(total - offset); err != nil {
		return "", 0, err
	}
	file, err := os.OpenFile(base+".part", flags, 0600)
	if err != nil {
		return "", 0, errors.New("无法写入下载文件")
	}
	defer file.Close()
	written, err := a.copyDownload(ctx, job, file, reader, offset, total)
	if err != nil {
		return "", 0, err
	}
	if written == 0 || total > 0 && written != total {
		return "", 0, errors.New("下载文件不完整")
	}
	if file.Sync() != nil || file.Close() != nil {
		return "", 0, errors.New("无法保存下载文件")
	}
	ext := ".mp4"
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "mp2t") {
		ext = ".ts"
	}
	return ext, written, nil
}

func (a *application) checkDownloadSpace(remaining int64) error {
	free, total := freeSpace(a.dir)
	if total > 0 && free-(32<<20) < remaining {
		return errors.New("存储空间不足")
	}
	return nil
}

func (a *application) copyDownload(ctx context.Context, job *downloadJob, file *os.File, r io.Reader, written, total int64) (int64, error) {
	buf := make([]byte, 64<<10)
	var last time.Time
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		n, err := r.Read(buf)
		if n > 0 {
			if time.Since(last) >= 250*time.Millisecond {
				if err := a.checkDownloadSpace(int64(n)); err != nil {
					return 0, err
				}
				a.downloadProgress(job, written, total)
				last = time.Now()
			}
			if _, e := file.Write(buf[:n]); e != nil {
				return 0, errors.New("写入下载文件失败")
			}
			written += int64(n)
		}
		if err == io.EOF {
			return written, nil
		}
		if err != nil {
			return 0, errors.New("下载连接中断")
		}
	}
}

func playlistParts(r io.Reader) (parts []string, master, fragmented bool, err error) {
	data, err := io.ReadAll(io.LimitReader(r, (8<<20)+1))
	if err != nil || len(data) > 8<<20 || !strings.HasPrefix(string(data), "#EXTM3U") {
		return nil, false, false, errors.New("播放列表格式无效")
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
			master = true
		case strings.HasPrefix(line, "#EXT-X-KEY:") && line != "#EXT-X-KEY:METHOD=NONE", strings.HasPrefix(line, "#EXT-X-BYTERANGE:"), strings.HasPrefix(line, "#EXT-X-MEDIA:TYPE=AUDIO") && strings.Contains(line, "URI="):
			return nil, false, false, errors.New("此播放列表不支持离线下载")
		case strings.HasPrefix(line, "#EXT-X-MAP:"):
			_, rest, ok := strings.Cut(line, `URI="`)
			u, _, closed := strings.Cut(rest, `"`)
			if !ok || !closed || strings.Contains(line, "BYTERANGE=") || len(parts) != 0 {
				return nil, false, false, errors.New("不支持此初始化分片")
			}
			fragmented = true
			parts = append(parts, u)
		case line != "" && !strings.HasPrefix(line, "#"):
			parts = append(parts, line)
		}
	}
	if len(parts) == 0 || fragmented && len(parts) == 1 {
		return nil, false, false, errors.New("播放列表没有分片")
	}
	return parts, master, fragmented, nil
}

func (a *application) downloadHLS(ctx context.Context, job *downloadJob, base, target string, r io.Reader) (string, int64, error) {
	root, err := url.Parse(target)
	if err != nil {
		return "", 0, err
	}
	prefix := strings.TrimSuffix(root.Path, "/video") + "/r/"
	fetch := func(raw string) (*http.Response, error) {
		u, err := url.Parse(raw)
		if err != nil || u.Host != root.Host || u.Scheme != root.Scheme || !strings.HasPrefix(u.Path, prefix) || strings.Contains(strings.TrimPrefix(u.Path, prefix), "/") {
			return nil, errors.New("无效分片地址")
		}
		resp, err := downloadResponse(ctx, raw, 0)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("下载分片返回 %d", resp.StatusCode)
		}
		return resp, nil
	}
	parts, master, fragmented, err := playlistParts(r)
	for depth := 0; err == nil && master; depth++ {
		if depth >= 4 {
			return "", 0, errors.New("播放列表嵌套层级过多")
		}
		resp, e := fetch(parts[0])
		if e != nil {
			return "", 0, e
		}
		parts, master, fragmented, err = playlistParts(resp.Body)
		resp.Body.Close()
	}
	if err != nil {
		return "", 0, err
	}
	// Incomplete HLS fragments cannot be resumed with a byte range on the master.
	part := base + ".hls.part"
	defer os.Remove(part)
	file, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return "", 0, errors.New("无法写入下载文件")
	}
	defer file.Close()
	var written int64
	for _, segment := range parts {
		resp, err := fetch(segment)
		if err != nil {
			return "", 0, err
		}
		before := written
		if err = a.checkDownloadSpace(max(resp.ContentLength, 0)); err == nil {
			written, err = a.copyDownload(ctx, job, file, resp.Body, written, 0)
		}
		resp.Body.Close()
		if err != nil {
			return "", 0, err
		}
		if before == written {
			return "", 0, errors.New("下载分片为空")
		}
		a.downloadProgress(job, written, 0)
	}
	if file.Sync() != nil || file.Close() != nil || os.Rename(part, base+".part") != nil {
		return "", 0, errors.New("无法保存下载文件")
	}
	if fragmented {
		return ".mp4", written, nil
	}
	return ".ts", written, nil
}
