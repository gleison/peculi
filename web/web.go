package web

import (
	"bytes"
	"embed"
	"errors"
	"html/template"
	"io"
)

//go:embed static/index.html
var files embed.FS

// Page is safe for concurrent rendering.
type Page struct{ template *template.Template }

func NewPage() (*Page, error) {
	t, err := template.ParseFS(files, "static/index.html")
	if err != nil {
		return nil, errors.New("page initialization failed")
	}
	return &Page{template: t}, nil
}

// Render buffers before writing so template failures cannot expose partial output.
func (p *Page) Render(w io.Writer, token string) error {
	var buffer bytes.Buffer
	if err := p.template.Execute(&buffer, struct{ CSRFToken string }{token}); err != nil {
		return errors.New("page rendering failed")
	}
	_, err := buffer.WriteTo(w)
	return err
}
