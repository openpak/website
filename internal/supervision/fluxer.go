package supervision

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

const (
	FluxerChat  = "chat"
	FluxerVoice = "chat_voice"
)

func ValidFluxer(level string) bool {
	return level == LevelOff || level == FluxerChat || level == FluxerVoice
}

// EffectiveFluxer applies the global communication restrictions first. A
// stock client exposes public posting, requests and DMs together. If those
// cannot all be allowed, deny access instead of weakening the profile.
func EffectiveFluxer(doc string) string {
	var p struct {
		Fluxer        string `json:"fluxer"`
		Communication struct {
			Mode     string `json:"mode"`
			Requests string `json:"friend_requests"`
			Posting  *bool  `json:"ugc_posting"`
			Free     string `json:"free_communication"`
		} `json:"communication"`
	}
	if json.Unmarshal([]byte(doc), &p) != nil || !ValidFluxer(p.Fluxer) {
		return LevelOff
	}
	c := p.Communication
	if (c.Mode != "" && c.Mode != "unrestricted") || (c.Requests != "" && c.Requests != "allowed") || (c.Posting != nil && !*c.Posting) || (c.Free != "" && c.Free != "allowed") {
		return LevelOff
	}
	return p.Fluxer
}

type AccountLevels struct {
	OpenVerse, Fluxer string
	Version           uint64
}

func (c *Client) AccountLevels(ctx context.Context, session, member string) (AccountLevels, error) {
	var data struct {
		Profile struct {
			OpenVerse string `json:"openverse"`
			Fluxer    string `json:"fluxer"`
		} `json:"profile"`
		Version uint64 `json:"version"`
	}
	if err := c.do(ctx, session, "GET", "/v1/me/members/"+url.PathEscape(member)+"/profile", nil, &data); err != nil {
		return AccountLevels{}, err
	}
	p := data.Profile
	if !ValidLevel(p.OpenVerse) {
		p.OpenVerse = LevelOff
	}
	if !ValidFluxer(p.Fluxer) {
		p.Fluxer = LevelOff
	}
	return AccountLevels{p.OpenVerse, p.Fluxer, data.Version}, nil
}

func (c *Client) SetFluxerLevel(ctx context.Context, session, member, level string, version uint64) error {
	if !ValidFluxer(level) || member == "" {
		return &Error{Status: http.StatusBadRequest, Msg: "bad level"}
	}
	return c.setLevel(ctx, session, member, "fluxer", level, &version)
}
