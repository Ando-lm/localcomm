package proto

import (
	"encoding/base64"

	"localcomm/internal/clip"
)

// NewClipMessage builds the wire message for a clipboard payload.
func NewClipMessage(c clip.Clip, origin, id string) Message {
	m := Message{
		T:      "clip",
		ID:     id,
		Origin: origin,
		Kind:   string(c.Kind),
		Text:   c.Text,
		MIME:   c.MIME,
	}
	if c.Kind == clip.KindImage {
		m.Data = base64.StdEncoding.EncodeToString(c.Data)
		m.Size = len(c.Data)
	}
	return m
}

// DecodeClip validates and decodes a clip message.
func DecodeClip(m Message, maxImage int) (clip.Clip, bool) {
	switch clip.Kind(m.Kind) {
	case clip.KindText:
		c := clip.Clip{Kind: clip.KindText, Text: m.Text}
		return c, c.Validate(maxImage) == nil
	case clip.KindImage:
		data, err := base64.StdEncoding.DecodeString(m.Data)
		if err != nil {
			return clip.Clip{}, false
		}
		c := clip.Clip{Kind: clip.KindImage, MIME: m.MIME, Data: data}
		return c, c.Validate(maxImage) == nil
	}
	return clip.Clip{}, false
}
