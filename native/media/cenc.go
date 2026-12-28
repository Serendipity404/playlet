package media

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// This is Playlet's own CENC (AES-CTR, MP4 'cenc' scheme) implementation.
// The whole encrypted MP4 is downloaded once per playback session and
// decrypted into a temporary file; HTTP Range requests from the player are
// then served from the plaintext file. Short-drama episodes are small enough
// for this to be both simple and reliable on Android and desktop.

const maxCENCBytes = 320 << 20

type cencTrackSample struct {
	offset     int64
	size       int64
	iv         [16]byte
	constIV    bool
	subsamples []cencSubsample
}

type cencSubsample struct {
	clear     uint32
	protected uint32
}

type box struct {
	kind        string
	start, body int
	end         int
}

var errCencFormat = errors.New("加密视频结构无法识别")

func readBoxes(data []byte, from, to int) ([]box, error) {
	var out []box
	for from < to {
		if to-from < 8 {
			return nil, errCencFormat
		}
		size := uint64(binary.BigEndian.Uint32(data[from:]))
		head := 8
		if size == 1 {
			if to-from < 16 {
				return nil, errCencFormat
			}
			size = binary.BigEndian.Uint64(data[from+8:])
			head = 16
		} else if size == 0 {
			size = uint64(to - from)
		}
		if size < uint64(head) || size > uint64(to-from) {
			return nil, errCencFormat
		}
		out = append(out, box{kind: string(data[from+4 : from+8]), start: from, body: from + head, end: from + int(size)})
		from += int(size)
	}
	return out, nil
}

func childBox(data []byte, from, to int, kind string) (box, bool) {
	boxes, err := readBoxes(data, from, to)
	if err != nil {
		return box{}, false
	}
	for _, b := range boxes {
		if b.kind == kind {
			return b, true
		}
	}
	return box{}, false
}

func tableAt(data []byte, b box, header int) ([]byte, int, error) {
	if b.end-b.body < header+4 {
		return nil, 0, errCencFormat
	}
	count := int(binary.BigEndian.Uint32(data[b.body+header:]))
	if count < 0 {
		return nil, 0, errCencFormat
	}
	return data[b.body+header+4 : b.end], count, nil
}

// parseCENCMoov extracts encrypted sample layout and rewrites the moov box in
// place so that it describes plaintext playable media.
func parseCENCMoov(moov []byte, constantKey []byte) ([]cencTrackSample, []byte, error) {
	root, err := readBoxes(moov, 0, len(moov))
	if err != nil || len(root) != 1 || root[0].kind != "moov" {
		return nil, nil, errCencFormat
	}
	out := append([]byte(nil), moov...)
	tracks, err := readBoxes(out, root[0].body, root[0].end)
	if err != nil {
		return nil, nil, errCencFormat
	}
	var samples []cencTrackSample
	for _, tr := range tracks {
		if tr.kind != "trak" {
			continue
		}
		ts, err := parseTrack(out, tr, constantKey)
		if err != nil {
			return nil, nil, err
		}
		samples = append(samples, ts...)
	}
	if len(samples) == 0 {
		return nil, nil, errors.New("视频中没有找到加密轨道")
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i].offset < samples[j].offset })
	return samples, out, nil
}

func parseTrack(moov []byte, trak box, key []byte) ([]cencTrackSample, error) {
	cur, ok := trak, true
	for _, kind := range []string{"mdia", "minf", "stbl"} {
		cur, ok = childBox(moov, cur.body, cur.end, kind)
		if !ok {
			return nil, errCencFormat
		}
	}
	stsd, ok := childBox(moov, cur.body, cur.end, "stsd")
	if !ok || stsd.end-stsd.body < 8 {
		return nil, errCencFormat
	}
	entries, err := readBoxes(moov, stsd.body+8, stsd.end)
	if err != nil || len(entries) != 1 {
		return nil, errCencFormat
	}
	entry := entries[0]
	headerLen := 0
	switch entry.kind {
	case "encv":
		headerLen = 78
	case "enca":
		headerLen = 28
	default:
		return nil, nil
	}
	if entry.end-entry.body < headerLen {
		return nil, errCencFormat
	}
	entryChildren, err := readBoxes(moov, entry.body+headerLen, entry.end)
	if err != nil {
		return nil, errCencFormat
	}
	var sinf box
	foundSinf := false
	for _, child := range entryChildren {
		if child.kind == "sinf" {
			sinf, foundSinf = child, true
			break
		}
	}
	if !foundSinf {
		return nil, errCencFormat
	}
	frma, ok1 := childBox(moov, sinf.body, sinf.end, "frma")
	schm, ok2 := childBox(moov, sinf.body, sinf.end, "schm")
	schi, ok3 := childBox(moov, sinf.body, sinf.end, "schi")
	if !ok1 || !ok2 || !ok3 || frma.end-frma.body < 4 || schm.end-schm.body < 8 {
		return nil, errCencFormat
	}
	scheme := string(moov[schm.body+4 : schm.body+8])
	if scheme != "cenc" {
		return nil, errors.New("暂不支持的加密方案 " + scheme)
	}
	tenc, ok := childBox(moov, schi.body, schi.end, "tenc")
	if !ok || tenc.end-tenc.body < 24 {
		return nil, errCencFormat
	}
	// Observed ISO/CMAF layout used by common encoders: version+flags(4),
	// reserved(2), default_isProtected(1), default_Per_Sample_IV_Size(1),
	// default_KID(16), optional constant IV length+bytes.
	protected := moov[tenc.body+6]
	ivSize := int(moov[tenc.body+7])
	var defaultIV [16]byte
	if protected == 1 && ivSize == 0 {
		if tenc.end-tenc.body < 26 {
			return nil, errCencFormat
		}
		constSize := int(moov[tenc.body+24])
		if constSize > 16 || constSize == 0 || tenc.end-tenc.body < 25+constSize {
			return nil, errCencFormat
		}
		copy(defaultIV[:], moov[tenc.body+25:tenc.body+25+constSize])
		ivSize = 16
	}
	if ivSize != 8 && ivSize != 16 {
		return nil, errCencFormat
	}
	_ = key

	boxes := map[string]box{}
	children, err := readBoxes(moov, cur.body, cur.end)
	if err != nil {
		return nil, errCencFormat
	}
	for _, c := range children {
		boxes[c.kind] = c
	}
	stsz, hasSize := boxes["stsz"]
	stsc, hasRun := boxes["stsc"]
	senc, hasSenc := boxes["senc"]
	if !hasSize || !hasRun || !hasSenc || stsz.end-stsz.body < 12 || senc.end-senc.body < 8 {
		return nil, errCencFormat
	}
	uniform := binary.BigEndian.Uint32(moov[stsz.body+4:])
	sizeRows, sampleCount, err := tableAt(moov, stsz, 8)
	if err != nil || (uniform == 0 && sampleCount > len(sizeRows)/4) {
		return nil, errCencFormat
	}
	runRows, runCount, err := tableAt(moov, stsc, 4)
	if err != nil || runCount == 0 || runCount > len(runRows)/12 {
		return nil, errCencFormat
	}
	offsetBox, hasOffset := boxes["stco"]
	wide := 4
	if co, ok := boxes["co64"]; ok {
		offsetBox, hasOffset, wide = co, true, 8
	}
	if !hasOffset {
		return nil, errCencFormat
	}
	offsetRows, chunkCount, err := tableAt(moov, offsetBox, 4)
	if err != nil || chunkCount > len(offsetRows)/wide {
		return nil, errCencFormat
	}
	sencFlags := moov[senc.body+3]
	useSubsamples := sencFlags&2 != 0
	auxRows, auxCount, err := tableAt(moov, senc, 4)
	if err != nil || auxCount != sampleCount {
		return nil, errCencFormat
	}
	samples := make([]cencTrackSample, 0, sampleCount)
	run := 0
	for chunk := 0; chunk < chunkCount && len(samples) < sampleCount; chunk++ {
		for run+1 < runCount && int(binary.BigEndian.Uint32(runRows[(run+1)*12:])) <= chunk+1 {
			run++
		}
		offset := int64(binary.BigEndian.Uint32(offsetRows[chunk*wide:]))
		if wide == 8 {
			offset = int64(binary.BigEndian.Uint64(offsetRows[chunk*wide:]))
		}
		runSamples := int(binary.BigEndian.Uint32(runRows[run*12+4:]))
		for i := 0; i < runSamples && len(samples) < sampleCount; i++ {
			s := cencTrackSample{offset: offset}
			if uniform == 0 {
				s.size = int64(binary.BigEndian.Uint32(sizeRows[len(samples)*4:]))
			} else {
				s.size = int64(uniform)
			}
			if s.size < 0 {
				return nil, errCencFormat
			}
			if len(auxRows) < ivSize {
				return nil, errCencFormat
			}
			if protected == 0 {
				copy(s.iv[:], defaultIV[:])
				s.constIV = true
			} else {
				copy(s.iv[:], auxRows[:ivSize])
				auxRows = auxRows[ivSize:]
				if useSubsamples {
					if len(auxRows) < 2 {
						return nil, errCencFormat
					}
					n := int(binary.BigEndian.Uint16(auxRows))
					auxRows = auxRows[2:]
					if len(auxRows) < n*6 {
						return nil, errCencFormat
					}
					s.subsamples = make([]cencSubsample, 0, n)
					for j := 0; j < n; j++ {
						s.subsamples = append(s.subsamples, cencSubsample{
							clear:     uint32(binary.BigEndian.Uint16(auxRows)),
							protected: binary.BigEndian.Uint32(auxRows[2:]),
						})
						auxRows = auxRows[6:]
					}
				}
			}
			samples = append(samples, s)
			offset += s.size
		}
	}
	if len(samples) != sampleCount {
		return nil, errCencFormat
	}
	// Convert the sample entry back to its original plaintext format and mark
	// sinf and senc as free boxes. Box sizes stay unchanged.
	copy(moov[entry.start+4:entry.start+8], moov[frma.body:frma.body+4])
	for _, kind := range []string{"senc", "saiz", "saio"} {
		if b, ok := boxes[kind]; ok {
			copy(moov[b.start+4:b.start+8], "free")
		}
	}
	copy(moov[sinf.start+4:sinf.start+8], "free")
	return samples, nil
}

func addCounter(counter *[16]byte, blocks uint64) {
	lo := binary.BigEndian.Uint64(counter[8:])
	newLo, carry := bits.Add64(lo, blocks, 0)
	hi := binary.BigEndian.Uint64(counter[:8]) + carry
	binary.BigEndian.PutUint64(counter[:8], hi)
	binary.BigEndian.PutUint64(counter[8:], newLo)
}

func xorCENC(block cipher.Block, iv [16]byte, position int64, data []byte) {
	if len(data) == 0 {
		return
	}
	counter := iv
	skip := int(position % 16)
	addCounter(&counter, uint64(position/16))
	var stream [16]byte
	block.Encrypt(stream[:], counter[:])
	if skip > 0 {
		n := min(len(data), 16-skip)
		for i := 0; i < n; i++ {
			data[i] ^= stream[skip+i]
		}
		data = data[n:]
		addCounter(&counter, 1)
	}
	for len(data) > 0 {
		block.Encrypt(stream[:], counter[:])
		n := min(len(data), 16)
		for i := 0; i < n; i++ {
			data[i] ^= stream[i]
		}
		data = data[n:]
		addCounter(&counter, 1)
	}
}

func decryptCENC(data []byte, samples []cencTrackSample, key []byte) error {
	block, err := aes.NewCipher(key)
	if err != nil {
		return errors.New("视频解密密钥无效")
	}
	for _, s := range samples {
		start, end := s.offset, s.offset+s.size
		if start < 0 || end > int64(len(data)) || start > end {
			return errCencFormat
		}
		region := data[start:end]
		if len(s.subsamples) == 0 {
			xorCENC(block, s.iv, 0, region)
			continue
		}
		pos := int64(0)
		protectedPos := int64(0)
		for _, sub := range s.subsamples {
			clearEnd := pos + int64(sub.clear)
			if clearEnd > int64(len(region)) {
				return errCencFormat
			}
			pos = clearEnd
			encEnd := pos + int64(sub.protected)
			if encEnd > int64(len(region)) {
				return errCencFormat
			}
			xorCENC(block, s.iv, protectedPos, region[pos:encEnd])
			protectedPos += int64(sub.protected)
			pos = encEnd
		}
	}
	return nil
}

func decryptCENCFile(raw []byte, key []byte) ([]byte, error) {
	if len(key) == 0 {
		return nil, errors.New("缺少解密密钥")
	}
	if len(raw) > maxCENCBytes || len(raw) < 16 {
		return nil, errors.New("加密视频过大或为空")
	}
	roots, err := readBoxes(raw, 0, len(raw))
	if err != nil {
		return nil, errCencFormat
	}
	moovIndex := -1
	for i, b := range roots {
		if b.kind == "moov" {
			moovIndex = i
			break
		}
	}
	if moovIndex < 0 {
		return nil, errCencFormat
	}
	mb := roots[moovIndex]
	moovCopy := append([]byte(nil), raw[mb.start:mb.end]...)
	samples, plainMoov, err := parseCENCMoov(moovCopy, key)
	if err != nil {
		return nil, err
	}
	out := append([]byte(nil), raw...)
	copy(out[mb.start:mb.end], plainMoov)
	if err := decryptCENC(out, samples, key); err != nil {
		return nil, err
	}
	return out, nil
}

var errCENCRangeUnsupported = errors.New("源站不支持分段读取")

type cencStreamState struct {
	routeURL  string
	total     int64
	moovStart int64
	moov      []byte
	samples   []cencTrackSample
	key       []byte
}

const cencChunkBytes = 512 * 1024

func (s *Session) cencStateMatches(route Route) bool {
	if s.cencStream == nil || s.cencStream.routeURL != route.URL {
		return false
	}
	return len(s.cencStream.key) == len(route.CENCKey) && string(s.cencStream.key) == string(route.CENCKey)
}

func decryptCENCSample(block cipher.Block, s cencTrackSample, region []byte) error {
	if len(s.subsamples) == 0 {
		xorCENC(block, s.iv, 0, region)
		return nil
	}
	pos := int64(0)
	protectedPos := int64(0)
	for _, sub := range s.subsamples {
		clearEnd := pos + int64(sub.clear)
		if clearEnd > int64(len(region)) {
			return errCencFormat
		}
		pos = clearEnd
		encEnd := pos + int64(sub.protected)
		if encEnd > int64(len(region)) {
			return errCencFormat
		}
		xorCENC(block, s.iv, protectedPos, region[pos:encEnd])
		protectedPos += int64(sub.protected)
		pos = encEnd
	}
	return nil
}

// cencFetch retrieves an inclusive byte range from the upstream encrypted file.
// ranged is false with errCENCRangeUnsupported when the server ignores Range.
func (g *Gateway) cencFetch(ctx context.Context, s *Session, route Route, start, end int64) ([]byte, int64, error) {
	reqCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, route.URL, nil)
	if err != nil {
		return nil, 0, err
	}
	for k, v := range route.Headers {
		if strings.EqualFold(k, "range") || strings.EqualFold(k, "host") || strings.EqualFold(k, "connection") {
			continue
		}
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 Chrome/124.0 Mobile Safari/537.36")
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	resp, err := g.net.Client(s.Source).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		_, _ = io.CopyN(io.Discard, resp.Body, 64)
		return nil, resp.ContentLength, errCENCRangeUnsupported
	}
	if resp.StatusCode != http.StatusPartialContent {
		return nil, 0, errors.New("源站返回 HTTP " + resp.Status)
	}
	total := contentRangeTotal(resp.Header.Get("Content-Range"))
	if total <= 0 {
		return nil, 0, errors.New("源站未返回视频长度")
	}
	limited := io.LimitReader(resp.Body, maxCENCBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, 0, err
	}
	if int64(len(data)) > maxCENCBytes {
		return nil, 0, errors.New("加密视频超过 320 MiB 限制")
	}
	if end >= total {
		want := total - start
		if want < 0 {
			want = 0
		}
		if int64(len(data)) > want {
			data = data[:want]
		}
	} else if int64(len(data)) != end-start+1 {
		return nil, 0, errors.New("源站返回的分段长度不正确")
	}
	return data, total, nil
}

func contentRangeTotal(header string) int64 {
	slash := strings.LastIndexByte(header, '/')
	if slash < 0 || slash == len(header)-1 {
		return 0
	}
	total, err := strconv.ParseInt(strings.TrimSpace(header[slash+1:]), 10, 64)
	if err != nil || total <= 0 {
		return 0
	}
	return total
}

func (g *Gateway) prepareCENCStream(ctx context.Context, s *Session, route Route) (*cencStreamState, error) {
	s.cencMu.Lock()
	defer s.cencMu.Unlock()
	if s.cencStateMatches(route) {
		return s.cencStream, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	initial, total, err := g.cencFetch(ctx, s, route, 0, cencChunkBytes-1)
	if err != nil {
		return nil, err
	}
	dataEnd := int64(len(initial)) - 1
	type topBox struct {
		kind  string
		start int64
		size  int64
	}
	var boxes []topBox
	for pos := 0; pos+8 <= len(initial); {
		size := int64(binary.BigEndian.Uint32(initial[pos:]))
		header := int64(8)
		if size == 1 {
			if pos+16 > len(initial) {
				return nil, errCencFormat
			}
			size = int64(binary.BigEndian.Uint64(initial[pos+8:]))
			header = 16
		} else if size == 0 {
			size = total - int64(pos)
		}
		if size < header || int64(pos)+size > total {
			return nil, errCencFormat
		}
		boxes = append(boxes, topBox{kind: string(initial[pos+4 : pos+8]), start: int64(pos), size: size})
		if int64(pos)+size > int64(len(initial)) {
			break
		}
		pos += int(size)
	}
	var moovStart, moovEnd int64
	found := false
	for _, b := range boxes {
		if b.kind == "moov" {
			moovStart = b.start
			moovEnd = b.start + b.size - 1
			found = true
			break
		}
	}
	// Walk top-level boxes beyond the initial window until moov is found.
	if !found && dataEnd+1 < total {
		offset := dataEnd + 1
		if len(boxes) > 0 {
			offset = boxes[len(boxes)-1].start + boxes[len(boxes)-1].size
		}
		for offset < total && !found {
			headEnd := min(offset+15, total-1)
			head, _, err := g.cencFetch(ctx, s, route, offset, headEnd)
			if err != nil {
				return nil, err
			}
			if len(head) < 8 {
				return nil, errCencFormat
			}
			size := int64(binary.BigEndian.Uint32(head))
			header := int64(8)
			if size == 1 {
				if len(head) < 16 {
					return nil, errCencFormat
				}
				size = int64(binary.BigEndian.Uint64(head[8:]))
				header = 16
			} else if size == 0 {
				size = total - offset
			}
			if size < header || offset+size > total {
				return nil, errCencFormat
			}
			if string(head[4:8]) == "moov" {
				moovStart, moovEnd, found = offset, offset+size-1, true
				break
			}
			offset += size
		}
	}
	if !found {
		return nil, errCencFormat
	}
	if moovEnd-moovStart+1 > 32<<20 {
		return nil, errors.New("视频元数据过大")
	}
	var moovCopy []byte
	if moovStart >= 0 && moovEnd < int64(len(initial)) {
		moovCopy = append([]byte(nil), initial[moovStart:moovEnd+1]...)
	} else {
		moovCopy, _, err = g.cencFetch(ctx, s, route, moovStart, moovEnd)
		if err != nil {
			return nil, err
		}
		if int64(len(moovCopy)) != moovEnd-moovStart+1 {
			return nil, errCencFormat
		}
	}
	samples, plainMoov, err := parseCENCMoov(moovCopy, route.CENCKey)
	if err != nil {
		return nil, err
	}
	s.cencStream = &cencStreamState{
		routeURL: route.URL, total: total, moovStart: moovStart,
		moov: plainMoov, samples: samples, key: append([]byte(nil), route.CENCKey...),
	}
	return s.cencStream, nil
}

func (g *Gateway) readCENCPlain(ctx context.Context, s *Session, route Route, st *cencStreamState, start, end int64) ([]byte, error) {
	if start < 0 || end < start || end >= st.total {
		return nil, errors.New("请求范围超出视频长度")
	}
	size := int(end - start + 1)
	samples := st.samples
	left := sort.Search(len(samples), func(i int) bool { return samples[i].offset+samples[i].size > start })
	right := sort.Search(len(samples), func(i int) bool { return samples[i].offset > end })
	fetchStart, fetchEnd := start, end
	if left < right {
		if samples[left].offset < fetchStart {
			fetchStart = samples[left].offset
		}
		last := samples[right-1]
		if lastEnd := last.offset + last.size - 1; lastEnd > fetchEnd {
			fetchEnd = lastEnd
		}
	}
	if fetchEnd >= st.total {
		fetchEnd = st.total - 1
	}
	raw, _, err := g.cencFetch(ctx, s, route, fetchStart, fetchEnd)
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) < fetchEnd-fetchStart+1 {
		return nil, errors.New("源站返回的分段长度不足")
	}
	out := make([]byte, size)
	copy(out, raw[start-fetchStart:start-fetchStart+int64(size)])
	// Replace the upstream encrypted-track moov with the rewritten plaintext moov.
	moovEnd := st.moovStart + int64(len(st.moov)) - 1
	overlapStart, overlapEnd := max(start, st.moovStart), min(end, moovEnd)
	if overlapStart <= overlapEnd {
		copy(out[overlapStart-start:overlapEnd-start+1], st.moov[overlapStart-st.moovStart:overlapEnd-st.moovStart+1])
	}
	if left < right {
		block, err := aes.NewCipher(st.key)
		if err != nil {
			return nil, errors.New("视频解密密钥无效")
		}
		for i := left; i < right; i++ {
			sample := samples[i]
			rawStart := sample.offset - fetchStart
			rawEnd := rawStart + sample.size
			if rawStart < 0 || rawEnd > int64(len(raw)) {
				return nil, errCencFormat
			}
			buf := append([]byte(nil), raw[rawStart:rawEnd]...)
			if err := decryptCENCSample(block, sample, buf); err != nil {
				return nil, err
			}
			oStart, oEnd := max(start, sample.offset), min(end, sample.offset+sample.size-1)
			if oStart <= oEnd {
				copy(out[oStart-start:oEnd-start+1], buf[oStart-sample.offset:oEnd-sample.offset+1])
			}
		}
	}
	return out, nil
}

func parseCENCRange(value string, total int64) (int64, int64, bool) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "bytes=") || strings.Contains(value, ",") {
		return 0, 0, false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(value, "bytes="))
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	if parts[0] == "" {
		n, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > total {
			n = total
		}
		return total - n, total - 1, true
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= total {
		return 0, 0, false
	}
	end := total - 1
	if parts[1] != "" {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start {
			return 0, 0, false
		}
		if end >= total {
			end = total - 1
		}
	}
	return start, end, true
}

func (g *Gateway) writeCENCStream(w http.ResponseWriter, r *http.Request, s *Session, route Route, st *cencStreamState, start, end int64) error {
	flusher, _ := w.(http.Flusher)
	for pos := start; pos <= end; {
		chunkEnd := min(pos+cencChunkBytes-1, end)
		chunk, err := g.readCENCPlain(r.Context(), s, route, st, pos, chunkEnd)
		if err != nil {
			return err
		}
		if _, err := w.Write(chunk); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		pos = chunkEnd + 1
	}
	return nil
}

func (g *Gateway) serveCENC(w http.ResponseWriter, r *http.Request, s *Session, route Route) {
	st, err := g.prepareCENCStream(r.Context(), s, route)
	if errors.Is(err, errCENCRangeUnsupported) {
		g.serveCENCFallback(w, r, s, route)
		return
	}
	if err != nil {
		http.Error(w, "解密失败: "+err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "no-store")
	start, end := int64(0), st.total-1
	status := http.StatusOK
	if value := r.Header.Get("Range"); value != "" {
		var ok bool
		start, end, ok = parseCENCRange(value, st.total)
		if !ok {
			w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(st.total, 10))
			http.Error(w, "invalid range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		status = http.StatusPartialContent
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, st.total))
	}
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	if r.Method == http.MethodHead {
		w.WriteHeader(status)
		return
	}
	// Fetch the first chunk before committing response headers so upstream
	// failures can still be reported as a gateway error.
	firstEnd := min(start+cencChunkBytes-1, end)
	first, err := g.readCENCPlain(r.Context(), s, route, st, start, firstEnd)
	if err != nil {
		http.Error(w, "解密失败: "+err.Error(), http.StatusBadGateway)
		return
	}
	w.WriteHeader(status)
	if _, err := w.Write(first); err != nil {
		return
	}
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	if firstEnd == end {
		return
	}
	_ = g.writeCENCStream(w, r, s, route, st, firstEnd+1, end)
}

func (g *Gateway) serveCENCFallback(w http.ResponseWriter, r *http.Request, s *Session, route Route) {
	path, err := g.prepareCENCSession(s, route)
	if err != nil {
		http.Error(w, "解密失败: "+err.Error(), http.StatusBadGateway)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "解密缓存不可用", http.StatusBadGateway)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.Error(w, "解密缓存不可用", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "video.mp4", info.ModTime(), f)
}

func (g *Gateway) prepareCENCSession(s *Session, route Route) (string, error) {
	s.cencMu.Lock()
	defer s.cencMu.Unlock()
	if s.cencPath != "" && s.cencRoute == s.currentRouteLocked() {
		return s.cencPath, nil
	}
	// Different route/quality: drop the previous decrypted file.
	if s.cencPath != "" {
		_ = os.Remove(s.cencPath)
		s.cencPath = ""
	}
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, route.URL, nil)
	if err != nil {
		return "", err
	}
	for k, v := range route.Headers {
		if strings.EqualFold(k, "range") || strings.EqualFold(k, "host") || strings.EqualFold(k, "connection") {
			continue
		}
		req.Header.Set(k, v)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 Chrome/124.0 Mobile Safari/537.36")
	}
	resp, err := g.net.Client(s.Source).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("源站返回 HTTP " + resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxCENCBytes+1))
	if err != nil {
		return "", err
	}
	if len(raw) > maxCENCBytes {
		return "", errors.New("加密视频超过 320 MiB 限制")
	}
	plain, err := decryptCENCFile(raw, route.CENCKey)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "playlet-cenc-*.mp4")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if _, err := f.Write(plain); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	_ = os.Chmod(name, 0o600)
	s.cencPath = name
	s.cencRoute = s.currentRouteLocked()
	s.cencFiles = append(s.cencFiles, name)
	return name, nil
}

func removeSessionFiles(s *Session) {
	s.cencMu.Lock()
	defer s.cencMu.Unlock()
	for _, p := range s.cencFiles {
		_ = os.Remove(p)
	}
	s.cencFiles = nil
	s.cencPath = ""
	s.cencStream = nil
}

func (s *Session) currentRouteLocked() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Index
}
