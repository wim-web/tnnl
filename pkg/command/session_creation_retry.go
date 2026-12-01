package command

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/smithy-go"
	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

var errSessionCreationUnknown = errors.New("AWS may have created a session, so tnnl stopped automatic retries. Check active Session Manager sessions before retrying")

type sessionCreationRetryer struct{ aws.Retryer }

func (r sessionCreationRetryer) IsErrorRetryable(err error) bool {
	return !errors.Is(err, errSessionCreationUnknown) && r.Retryer.IsErrorRetryable(err)
}

func (r sessionCreationRetryer) GetAttemptToken(ctx context.Context) (func(error) error, error) {
	if v2, ok := r.Retryer.(aws.RetryerV2); ok {
		return v2.GetAttemptToken(ctx)
	}
	return r.GetInitialToken(), nil
}

// Only classify the create request's own HTTP exchange. A credential provider
// can also report a transport error before the create request is sent.
func classifySessionCreationError(stack *middleware.Stack) error {
	classify := func(
		ctx context.Context, in middleware.DeserializeInput, next middleware.DeserializeHandler,
	) (middleware.DeserializeOutput, middleware.Metadata, error) {
		out, meta, err := next.HandleDeserialize(ctx, in)
		resp, ok := out.RawResponse.(*smithyhttp.Response)
		if err != nil && ok && sessionCreationUncertain(resp.StatusCode, err) {
			err = fmt.Errorf("%w. %w", err, errSessionCreationUnknown)
		}
		return out, meta, err
	}
	return stack.Deserialize.Add(middleware.DeserializeMiddlewareFunc("SessionCreationOutcome", classify), middleware.Before)
}

func sessionCreationUncertain(status int, err error) bool {
	if status == 0 { // The SDK supplies an empty HTTP response on transport failure.
		if op, ok := errors.AsType[*net.OpError](err); ok {
			// net/http sets "proxyconnect" before sending CONNECT or the service request.
			return op.Op != "dial" && op.Op != "proxyconnect"
		}
		_, dnsFailure := errors.AsType[*net.DNSError](err)
		return !dnsFailure
	}
	if apiErr, ok := errors.AsType[smithy.APIError](err); ok {
		code := apiErr.ErrorCode()
		if _, throttled := retry.DefaultThrottleErrorCodes[code]; throttled {
			return false
		}
		if code == "RequestTimeout" || code == "RequestTimeoutException" {
			return true
		}
	}
	return status < http.StatusBadRequest || status >= http.StatusInternalServerError || status == http.StatusRequestTimeout
}
