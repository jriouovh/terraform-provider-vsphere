// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package viapi

import (
	"context"
	"errors"
	"io"
	"log"
	"time"

	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/soap"
)

const (
	eofRetryMaxAttempts = 3
	eofRetryBackoff     = 500 * time.Millisecond
)

// eofRetryRoundTripper retries read requests that fail with io.EOF. vCenter can
// close an idle keep-alive connection between requests; the next read then
// fails with EOF before it reaches the server, so re-issuing it on a fresh
// connection is safe. Only property retrieval (read) requests are retried to
// avoid re-applying mutations.
type eofRetryRoundTripper struct {
	soap.RoundTripper
	maxAttempts int
	backoff     time.Duration
}

// RetryReadsOnEOF wraps rt so that read requests failing with io.EOF are retried.
func RetryReadsOnEOF(rt soap.RoundTripper) soap.RoundTripper {
	return &eofRetryRoundTripper{
		RoundTripper: rt,
		maxAttempts:  eofRetryMaxAttempts,
		backoff:      eofRetryBackoff,
	}
}

func (rt *eofRetryRoundTripper) RoundTrip(ctx context.Context, req, res soap.HasFault) error {
	if !isReadRequest(req) {
		return rt.RoundTripper.RoundTrip(ctx, req, res)
	}

	var err error
	for attempt := 1; attempt <= rt.maxAttempts; attempt++ {
		err = rt.RoundTripper.RoundTrip(ctx, req, res)
		if err == nil || !isEOFError(err) {
			return err
		}
		log.Printf("[WARN] vSphere API read returned EOF, retrying (attempt %d/%d)", attempt, rt.maxAttempts)
		if attempt < rt.maxAttempts {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(rt.backoff):
			}
		}
	}
	return err
}

func isEOFError(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func isReadRequest(req soap.HasFault) bool {
	switch req.(type) {
	case *methods.RetrievePropertiesExBody,
		*methods.ContinueRetrievePropertiesExBody,
		*methods.RetrievePropertiesBody:
		return true
	default:
		return false
	}
}
