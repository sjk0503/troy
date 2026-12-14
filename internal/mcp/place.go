package mcp

import (
	"encoding/base64"
	"encoding/json"
	"errors"
)

// Place is what a Troy server needs to know about the folder a client works in, worked out on
// the client's own machine (ExaminePlace), because a server must never take its own file
// system for the client's. See docs/REMOTE.md, "No folders on the server".
//
// It travels as the Troy-Place header: EncodePlace and DecodePlace.
type Place struct {
	// Folder is the working folder, as the client's machine spells it.
	Folder string `json:"folder"`
}

// ExaminePlace looks at folder on this machine's file system and returns what a server needs
// to resolve it as a local server would. home is the person's home folder.
func ExaminePlace(folder, home string) Place {
	return Place{Folder: folder}
}

// EncodePlace is the Troy-Place header's value: the place as JSON, in base64url without padding.
func EncodePlace(place Place) (string, error) {
	text, err := json.Marshal(place)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(text), nil
}

// DecodePlace reads a Troy-Place header's value. Members it does not know are ignored, so a
// newer bridge can talk to an older server.
func DecodePlace(text string) (Place, error) {
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil {
		return Place{}, errors.New("the place is not base64url without padding")
	}
	var place Place
	if err := json.Unmarshal(raw, &place); err != nil {
		return Place{}, errors.New("the place is not a JSON object of the expected shape")
	}
	if place.Folder == "" {
		return Place{}, errors.New("the place names no folder")
	}
	return place, nil
}

// SetPlace sets, for the requests that follow, the place a remote server (ServerOptions.Remote)
// takes for its working folder; nil means the client named none. A local server ignores it.
func (s *Server) SetPlace(place *Place) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if !s.remote {
		return
	}
	s.place = place
}

// SetAgentOverride sets what replaces a remote server's agent label, as TROY_AGENT does for a
// local one (the Troy-Agent header); "" means none. A local server ignores it.
func (s *Server) SetAgentOverride(label string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if !s.remote {
		return
	}
	s.agentOverride = label
}
