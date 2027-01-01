package service

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"

	"playlet/covers"
	"playlet/source"
	"playlet/store"
)

func dramaSource(d Params) string {
	src := text(d, "source")
	if src == "" {
		if id := text(d, "id"); strings.Contains(id, ":") {
			src = strings.SplitN(id, ":", 2)[0]
		}
	}
	return src
}

func validDrama(u store.User, src string, d Params) error {
	id := text(d, "id")
	if src == "" || !strings.HasPrefix(id, src+":") || len(id) <= len(src)+1 {
		return errors.New("剧目标识无效")
	}
	if !u.Can(src) {
		return denied
	}
	return nil
}

func playbackError(src string, err error) error {
	var resolveErr *source.SourceError
	if src != "supjav" || !errors.As(err, &resolveErr) {
		return err
	}
	// Keep installed modules that still suggest opening the website compatible with the native player.
	message := resolveErr.Message
	switch resolveErr.Code {
	case "web_player_required":
		message = "SupJav 此条目暂无应用内播放线路"
	case "upstream_changed":
		message = strings.TrimSuffix(message, "，请打开官网查看")
	case "not_found":
		message = strings.TrimSuffix(message, "，请打开官网确认")
	}
	if message == resolveErr.Message {
		return err
	}
	return &source.SourceError{Code: resolveErr.Code, Message: message}
}

func (a *application) rankingRequest(ctx context.Context, user store.User, p Params) (Params, error) {
	selected := text(p, "source")
	if selected != "" && !a.canUseSource(user, selected) {
		return nil, denied
	}
	if text(p, "action") == "rankings" {
		if selected == "" {
			return nil, errors.New("缺少榜单站源")
		}
		return a.eng.Rankings(ctx, selected, text(p, "board"), int(numberValue(p["page"])))
	}

	items := []Params{}
	for _, source := range a.eng.Sources().SourceList() {
		if !source.Rankings || (selected != "" && selected != source.ID) || !a.canUseSource(user, source.ID) {
			continue
		}
		boards, err := a.eng.RankingBoards(ctx, source.ID)
		if err != nil {
			return nil, err
		}
		for _, board := range boards {
			if board.ID != "" && board.Name != "" {
				items = append(items, Params{"source": source.ID, "id": board.ID, "name": board.Name})
			}
		}
	}
	return Params{"items": items}, nil
}

func (a *application) mediaRequest(u store.User, p Params) string {
	action, owner := text(p, "action"), text(p, "session")
	ctx := context.Background()
	if key := readKey(p); key != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		read := &pendingRead{cancel: cancel}
		if old, ok := a.devices.reads.Swap(key, read); ok {
			old.(*pendingRead).cancel()
		}
		defer func() { a.devices.reads.CompareAndDelete(key, read); cancel() }()
	}
	switch action {
	case "categories":
		src := text(p, "source")
		if src == "" {
			return fail("缺少站源")
		}
		if !a.canUseSource(u, src) {
			return result(nil, denied)
		}
		data, err := a.eng.Categories(ctx, src)
		return result(data, err)
	case "catalog":
		src := text(p, "source")
		if src == "" || !a.canUseSource(u, src) {
			return result(nil, denied)
		}
		return a.catalogRequest(ctx, p, src)
	case "suggestions":
		return result(Params{"items": []any{}}, nil)
	case "rankingBoards", "rankings":
		return result(a.rankingRequest(ctx, u, p))
	case "cover":
		d := object(p["drama"])
		src := dramaSource(d)
		if err := validDrama(u, src, d); err != nil {
			return result(nil, err)
		}
		if !a.canUseSource(u, src) {
			return result(nil, denied)
		}
		address := text(d, "cover")
		var bytes []byte
		var err error
		if address == "" {
			err = errors.New("没有封面")
		} else {
			bytes, err = a.eng.Cover(ctx, src, address, p["force"] == true)
		}
		if p["refreshHistory"] == true && (address == "" || errors.Is(err, covers.ErrUnavailable)) {
			if detail, detailErr := a.eng.Detail(ctx, src, d); detailErr == nil {
				updated := text(object(detail["drama"]), "cover")
				if updated != "" && updated != address {
					bytes, err = a.eng.Cover(ctx, src, updated, false)
				}
			}
		}
		if err != nil {
			return result(nil, err)
		}
		return result(Params{"bytes": base64.StdEncoding.EncodeToString(bytes), "contentType": covers.ContentType(bytes)}, nil)
	case "detail", "metadata":
		d := object(p["drama"])
		src := dramaSource(d)
		if err := validDrama(u, src, d); err != nil {
			return result(nil, err)
		}
		if !a.canUseSource(u, src) {
			return result(nil, denied)
		}
		data, err := a.eng.Detail(ctx, src, d)
		if err != nil {
			return result(nil, err)
		}
		return result(data, nil)
	case "followCheck":
		d := object(p["drama"])
		src := dramaSource(d)
		if err := validDrama(u, src, d); err != nil {
			return result(nil, err)
		}
		if !a.canUseSource(u, src) {
			return result(nil, denied)
		}
		data, err := a.eng.Detail(ctx, src, d)
		if err != nil {
			return result(nil, err)
		}
		// Return the refreshed drama in the shape stored in the library.
		out := Params{"drama": data["drama"]}
		if warning, ok := data["warning"]; ok {
			out["warning"] = warning
		}
		return result(out, nil)
	case "resolve":
		d, chapter := object(p["drama"]), object(p["chapter"])
		src := dramaSource(d)
		if err := validDrama(u, src, d); err != nil {
			return result(nil, err)
		}
		if !a.canUseSource(u, src) {
			return result(nil, denied)
		}
		if text(chapter, "id") == "" {
			return fail("分集标识无效")
		}
		index, quality := int(numberValue(p["index"])), int(numberValue(p["quality"]))
		plan, err := a.eng.Resolve(ctx, owner, src, d, chapter, index, quality)
		if err != nil {
			return result(nil, playbackError(src, err))
		}
		return a.track(owner, src, plan)
	case "fallback":
		token := text(p, "playbackSession")
		v, ok := a.players.Load(token)
		if !ok || v.(playback).owner != owner {
			return result(nil, denied)
		}
		plan, err := a.eng.Fallback(owner, token)
		if err != nil {
			return result(nil, err)
		}
		return result(plan, nil)
	case "release":
		token := text(p, "playbackSession")
		v, ok := a.players.Load(token)
		if !ok || v.(playback).owner != owner {
			return result(nil, denied)
		}
		a.players.Delete(token)
		a.eng.Release(owner, token)
		return result(true, nil)
	case "danmaku":
		token := text(p, "playbackSession")
		v, ok := a.players.Load(token)
		if !ok || v.(playback).owner != owner {
			return result(nil, denied)
		}
		duration := int(numberValue(p["durationMs"]))
		if duration < 0 {
			duration = 0
		}
		data, err := a.eng.Danmaku(ctx, owner, token, duration)
		return result(data, err)
	case "localPlayback":
		return a.localPlayback(u, p)
	case "cast":
		return a.cast(p)
	case "downloads", "enqueueDownloads", "controlDownloads":
		return a.downloads(u, p)
	}
	return fail("不支持此操作")
}

type pendingRead struct{ cancel context.CancelFunc }

func (a *application) cancelRead(p Params) string {
	read, ok := a.devices.reads.LoadAndDelete(readKey(p))
	if ok {
		read.(*pendingRead).cancel()
	}
	return result(Params{"cancelled": ok}, nil)
}
