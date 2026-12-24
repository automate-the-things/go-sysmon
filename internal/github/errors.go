// Copyright (c) 2026 Jeremy Hahn
// Copyright (c) 2026 Automate The Things, LLC
//
// This file is part of go-sysmon.
//
// go-sysmon is dual-licensed:
//
// 1. GNU Affero General Public License v3.0 (AGPL-3.0)
//    See LICENSE file or visit https://www.gnu.org/licenses/agpl-3.0.html
//
// 2. Commercial License
//    Contact licensing@automatethethings.com for commercial licensing options.

package github

import "strconv"

// RequestError reports a request that got no usable answer: it could not be
// built or sent, or its answer could not be read or decoded.
type RequestError struct {
	Method string
	Path   string
	Cause  error
}

func (e *RequestError) Error() string {
	return "github: " + e.Method + " " + e.Path + ": " + e.Cause.Error()
}

func (e *RequestError) Unwrap() error { return e.Cause }

// APIError reports a request GitHub answered with a status other than 2xx.
type APIError struct {
	Method string
	Path   string
	Status int
	Body   string
}

func (e *APIError) Error() string {
	msg := "github: " + e.Method + " " + e.Path + ": HTTP " + strconv.Itoa(e.Status)
	if e.Body != "" {
		msg += ": " + e.Body
	}
	return msg
}

// LabelNotFoundError reports a label name the repository does not have.
type LabelNotFoundError struct {
	Label string
}

func (e *LabelNotFoundError) Error() string {
	return "github: the repository has no label " + strconv.Quote(e.Label)
}

// LabelNotAppliedError reports an issue that was filed but does not carry its
// label after two attempts. The issue exists; it is invisible to anything that
// queries by that label until someone labels it.
type LabelNotAppliedError struct {
	Issue int64
	Label string
}

func (e *LabelNotAppliedError) Error() string {
	return "github: issue #" + strconv.FormatInt(e.Issue, 10) + " was filed but label " +
		strconv.Quote(e.Label) + " did not stick; label it by hand"
}
