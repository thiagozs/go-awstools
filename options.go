package awstools

import (
	"fmt"
	"net/url"
)

// Option configures AWSTools.
type Option func(*AWSToolsParams) error

// Options is kept as an alias for backward compatibility.
// Deprecated: use Option.
type Options = Option

type AWSToolsParams struct {
	region       string
	accessKeyID  string
	secretKey    string
	sessionToken string
	bufferLimit  int // limit buffer channel for read file
	workersRLS   int // amount of worker read line Stream
	endpoint     string
	disableSSL   bool
}

func newAWSToolsParams(opts ...Options) (*AWSToolsParams, error) {
	awsToolsParams := &AWSToolsParams{}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(awsToolsParams); err != nil {
			return nil, err
		}
	}
	// set sensible defaults
	if awsToolsParams.bufferLimit == 0 {
		awsToolsParams.bufferLimit = 100
	}
	if awsToolsParams.workersRLS == 0 {
		awsToolsParams.workersRLS = 4
	}
	if awsToolsParams.bufferLimit < 0 {
		return nil, fmt.Errorf("buffer limit must not be negative")
	}
	if awsToolsParams.workersRLS < 0 {
		return nil, fmt.Errorf("worker count must not be negative")
	}
	if (awsToolsParams.accessKeyID == "") != (awsToolsParams.secretKey == "") {
		return nil, fmt.Errorf("access key ID and secret key must be provided together")
	}
	if awsToolsParams.sessionToken != "" && awsToolsParams.accessKeyID == "" {
		return nil, fmt.Errorf("session token requires an access key ID and secret key")
	}
	if awsToolsParams.endpoint != "" {
		u, err := url.ParseRequestURI(awsToolsParams.endpoint)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, fmt.Errorf("endpoint must be an absolute HTTP or HTTPS URL")
		}
		if awsToolsParams.disableSSL {
			u.Scheme = "http"
			awsToolsParams.endpoint = u.String()
		}
	} else if awsToolsParams.disableSSL {
		return nil, fmt.Errorf("DisableSSL requires a custom endpoint")
	}
	return awsToolsParams, nil
}

func WithEndpoint(endpoint string) Options {
	return func(p *AWSToolsParams) error {
		p.endpoint = endpoint
		return nil
	}
}

func WithRegion(region string) Options {
	return func(p *AWSToolsParams) error {
		p.region = region
		return nil
	}
}

func WithAccessKeyID(accessKeyID string) Options {
	return func(p *AWSToolsParams) error {
		p.accessKeyID = accessKeyID
		return nil
	}
}

func WithSecretKey(secretKey string) Options {
	return func(p *AWSToolsParams) error {
		p.secretKey = secretKey
		return nil
	}
}

func WithSessionToken(sessionToken string) Options {
	return func(p *AWSToolsParams) error {
		p.sessionToken = sessionToken
		return nil
	}
}

func WithBufferLimit(bufferLimit int) Options {
	return func(p *AWSToolsParams) error {
		p.bufferLimit = bufferLimit
		return nil
	}
}

func WithAmountWorkersRLS(workersRLS int) Options {
	return func(p *AWSToolsParams) error {
		p.workersRLS = workersRLS
		return nil
	}
}

func WithDisableSSL(disable bool) Options {
	return func(p *AWSToolsParams) error {
		p.disableSSL = disable
		return nil
	}
}

// getters -----

func (p *AWSToolsParams) Region() string {
	return p.region
}

func (p *AWSToolsParams) AccessKeyID() string {
	return p.accessKeyID
}

func (p *AWSToolsParams) SecretKey() string {
	return p.secretKey
}

func (p *AWSToolsParams) SessionToken() string {
	return p.sessionToken
}

func (p *AWSToolsParams) BufferLimit() int {
	return p.bufferLimit
}

func (p *AWSToolsParams) AmountWorkersRLS() int {
	return p.workersRLS
}

func (p *AWSToolsParams) Endpoint() string {
	return p.endpoint
}

func (p *AWSToolsParams) DisableSSL() bool {
	return p.disableSSL
}

// setters -----

func (p *AWSToolsParams) SetRegion(region string) {
	p.region = region
}

func (p *AWSToolsParams) SetAccessKeyID(accessKeyID string) {
	p.accessKeyID = accessKeyID
}

func (p *AWSToolsParams) SetSecretKey(secretKey string) {
	p.secretKey = secretKey
}

func (p *AWSToolsParams) SetSessionToken(sessionToken string) {
	p.sessionToken = sessionToken
}

func (p *AWSToolsParams) SetBufferLimit(bufferLimit int) {
	p.bufferLimit = bufferLimit
}

func (p *AWSToolsParams) SetAmountWorkersRLS(workersRLS int) {
	p.workersRLS = workersRLS
}

func (p *AWSToolsParams) SetEndpoint(endpoint string) {
	p.endpoint = endpoint
}

func (p *AWSToolsParams) SetDisableSSL(disable bool) {
	p.disableSSL = disable
}
