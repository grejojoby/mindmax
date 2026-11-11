// Package providers contains a disposable P0.5 connection probe, not an application gateway.
package providers

import "errors"

type Capability string

const (
	Text         Capability = "text"
	Audio        Capability = "audio"
	Embeddings   Capability = "embeddings"
	AgentActions Capability = "agent_actions"
)

// Policy keeps permissions independent. Text permission cannot authorize audio or tools.
type Policy struct {
	ExternalText         bool
	ExternalAudio        bool
	ExternalEmbeddings   bool
	ExternalAgentActions bool
}

var (
	ErrPolicy   = errors.New("external processing is not enabled for this capability")
	ErrConfig   = errors.New("invalid probe configuration")
	ErrNetwork  = errors.New("provider request failed or was canceled")
	ErrProvider = errors.New("provider rejected the request")
	ErrResponse = errors.New("provider returned an invalid or incomplete response")
)

func (p Policy) Check(capability Capability) error {
	allowed := false
	switch capability {
	case Text:
		allowed = p.ExternalText
	case Audio:
		allowed = p.ExternalAudio
	case Embeddings:
		allowed = p.ExternalEmbeddings
	case AgentActions:
		allowed = p.ExternalAgentActions
	}
	if !allowed {
		return ErrPolicy
	}
	return nil
}
