package handler

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"familyhandover/internal/apperr"
	"familyhandover/internal/clock"
	"familyhandover/internal/jwt"
	"familyhandover/internal/render"
)

var fileRe = regexp.MustCompile(`^[a-f0-9-]{36}\.(jpg|png)$`)
var familyRe = regexp.MustCompile(`^[a-f0-9-]{36}$`)

func (s *Server) inviteQRCode(w http.ResponseWriter, r *http.Request) {
	claims, err := jwt.Parse(s.cfg.Auth.JWTSecret, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), time.Now())
	if err != nil {
		render.Fail(w, apperr.Unauthorized("请先登录"), s.log)
		return
	}
	raw, err := s.svc.InviteQRCode(r.Context(), claims.OpenID, r.URL.Query().Get("code"))
	if err != nil {
		render.Fail(w, err, s.log)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(raw)
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	fail := func(e error) { render.Fail(w, e, s.log) }
	claims, e := jwt.Parse(s.cfg.Auth.JWTSecret, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), time.Now())
	if e != nil {
		fail(apperr.Unauthorized("请先登录"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.Upload.MaxSize+(1<<20))
	if e = r.ParseMultipartForm(s.cfg.Upload.MaxSize); e != nil {
		fail(apperr.Invalid("上传内容无效或过大"))
		return
	}
	defer r.MultipartForm.RemoveAll()
	family := r.FormValue("familyId")
	if e = s.svc.UploadAllowed(r.Context(), claims.OpenID, family); e != nil {
		fail(e)
		return
	}
	f, _, e := r.FormFile("file")
	if e != nil {
		fail(apperr.Invalid("请选择图片"))
		return
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, s.cfg.Upload.MaxSize+1))
	if e != nil {
		fail(e)
		return
	}
	if int64(len(raw)) > s.cfg.Upload.MaxSize {
		fail(apperr.Invalid("图片超过大小限制"))
		return
	}
	c, format, e := image.DecodeConfig(bytes.NewReader(raw))
	if e != nil || c.Width < 1 || c.Height < 1 || int64(c.Width)*int64(c.Height) > 30000000 || (format != "jpeg" && format != "png") {
		fail(apperr.Invalid("仅支持有效的 JPG 或 PNG 图片"))
		return
	}
	if e = s.svc.CheckImage(r.Context(), raw); e != nil {
		fail(e)
		return
	}
	ext := ".jpg"
	if format == "png" {
		ext = ".png"
	}
	name := clock.UUID() + ext
	dir := filepath.Join(s.cfg.Upload.Dir, family)
	if e = os.MkdirAll(dir, 0700); e != nil {
		fail(e)
		return
	}
	if e = os.WriteFile(filepath.Join(dir, name), raw, 0600); e != nil {
		fail(e)
		return
	}
	p := "/files/" + family + "/" + name
	render.OK(w, map[string]any{"path": p, "url": s.svc.FileURL(family, p)})
}
func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	family, name := r.PathValue("family"), r.PathValue("name")
	exp, e := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
	if e != nil || exp > clock.NowMS()+11*60000 || !s.svc.VerifyFileSig(r.URL.Path, exp, r.URL.Query().Get("sig")) {
		http.Error(w, "link expired", 403)
		return
	}
	if !familyRe.MatchString(family) || !fileRe.MatchString(name) {
		http.Error(w, "invalid path", 400)
		return
	}
	var n int
	if e = s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM families WHERE id=? AND status='active'`, family).Scan(&n); e != nil || n != 1 {
		http.Error(w, "unavailable", 404)
		return
	}
	w.Header().Set("Cache-Control", "private,max-age=60")
	http.ServeFile(w, r, filepath.Join(s.cfg.Upload.Dir, family, name))
}
