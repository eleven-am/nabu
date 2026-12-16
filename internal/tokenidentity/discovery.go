package tokenidentity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	openIDConfigurationPath = "/.well-known/openid-configuration"
	oauthMetadataPath       = "/.well-known/oauth-authorization-server"
	maxMetadataBytes        = 1 << 20
)

type issuerMetadata struct {
	Issuer  string `json:"issuer"`
	JWKSURI string `json:"jwks_uri"`
}

func discoverJWKSURI(ctx context.Context, client *http.Client, issuer string) (string, error) {
	locations, err := metadataLocations(issuer)
	if err != nil {
		return "", err
	}
	var failures []error
	for _, location := range locations {
		jwksURI, err := fetchJWKSURI(ctx, client, location, issuer)
		if err == nil {
			return jwksURI, nil
		}
		failures = append(failures, err)
	}
	return "", fmt.Errorf("discover the signing keys of issuer %q: %w", issuer, errors.Join(failures...))
}

func metadataLocations(issuer string) ([]string, error) {
	parsed, err := url.Parse(issuer)
	if err != nil {
		return nil, fmt.Errorf("parse issuer: %w", err)
	}
	path := strings.TrimRight(parsed.Path, "/")
	openID := *parsed
	openID.Path = path + openIDConfigurationPath
	authorizationServer := *parsed
	authorizationServer.Path = oauthMetadataPath + path
	return []string{openID.String(), authorizationServer.String()}, nil
}

func fetchJWKSURI(ctx context.Context, client *http.Client, location, issuer string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s answered %d", location, response.StatusCode)
	}
	var metadata issuerMetadata
	if err = json.NewDecoder(io.LimitReader(response.Body, maxMetadataBytes)).Decode(&metadata); err != nil {
		return "", fmt.Errorf("%s is not issuer metadata: %w", location, err)
	}
	if metadata.Issuer != issuer {
		return "", fmt.Errorf("%s names issuer %q, not %q", location, metadata.Issuer, issuer)
	}
	if metadata.JWKSURI == "" {
		return "", fmt.Errorf("%s names no jwks_uri", location)
	}
	return metadata.JWKSURI, nil
}
