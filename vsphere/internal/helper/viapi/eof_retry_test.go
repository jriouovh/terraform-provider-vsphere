// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package viapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/vmware/govmomi/vim25/methods"
	"github.com/vmware/govmomi/vim25/soap"
)

type fakeRoundTripper struct {
	calls    int
	failWith error
	failFor  int
}

func (f *fakeRoundTripper) RoundTrip(_ context.Context, _, _ soap.HasFault) error {
	f.calls++
	if f.calls <= f.failFor {
		return f.failWith
	}
	return nil
}

func newTestRetrier(rt soap.RoundTripper) *eofRetryRoundTripper {
	return &eofRetryRoundTripper{RoundTripper: rt, maxAttempts: 3, backoff: 0}
}

func TestRetryReadsOnEOF(t *testing.T) {
	readReq := &methods.RetrievePropertiesExBody{}
	writeReq := &methods.PowerOnVM_TaskBody{}

	cases := []struct {
		name          string
		req           soap.HasFault
		failWith      error
		failFor       int
		expectedCalls int
		expectErr     bool
	}{
		{
			name:          "read recovers after transient EOF",
			req:           readReq,
			failWith:      io.EOF,
			failFor:       2,
			expectedCalls: 3,
			expectErr:     false,
		},
		{
			name:          "read gives up after max attempts",
			req:           readReq,
			failWith:      io.EOF,
			failFor:       5,
			expectedCalls: 3,
			expectErr:     true,
		},
		{
			name:          "read retries wrapped EOF",
			req:           readReq,
			failWith:      fmt.Errorf("Post \"https://vcenter/sdk\": %w", io.EOF),
			failFor:       1,
			expectedCalls: 2,
			expectErr:     false,
		},
		{
			name:          "read does not retry non-EOF error",
			req:           readReq,
			failWith:      errors.New("boom"),
			failFor:       5,
			expectedCalls: 1,
			expectErr:     true,
		},
		{
			name:          "write is not retried on EOF",
			req:           writeReq,
			failWith:      io.EOF,
			failFor:       5,
			expectedCalls: 1,
			expectErr:     true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRoundTripper{failWith: tc.failWith, failFor: tc.failFor}
			rt := newTestRetrier(fake)
			err := rt.RoundTrip(context.Background(), tc.req, &methods.RetrievePropertiesExBody{})
			if tc.expectErr && err == nil {
				t.Fatal("expected error, got none")
			}
			if !tc.expectErr && err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			if fake.calls != tc.expectedCalls {
				t.Fatalf("expected %d calls, got %d", tc.expectedCalls, fake.calls)
			}
		})
	}
}

func TestRetryReadsOnEOFContextCancel(t *testing.T) {
	fake := &fakeRoundTripper{failWith: io.EOF, failFor: 5}
	rt := &eofRetryRoundTripper{RoundTripper: fake, maxAttempts: 3, backoff: time.Hour}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := rt.RoundTrip(ctx, &methods.RetrievePropertiesExBody{}, &methods.RetrievePropertiesExBody{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if fake.calls != 1 {
		t.Fatalf("expected 1 call before cancel, got %d", fake.calls)
	}
}
