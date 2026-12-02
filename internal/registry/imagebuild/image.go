package imagebuild

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	maxImageRefLength = 255
	maxTagLength      = 128
	defaultTag        = "latest"
)

var (
	// Grammar follows the distribution reference spec (domain, path, tag),
	// without digests.
	domainComponentRe = regexp.MustCompile(`^(?:[a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9-]*[a-zA-Z0-9])$`)
	portRe            = regexp.MustCompile(`^[0-9]{1,5}$`)
	pathComponentRe   = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*$`)
	tagRe             = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
)

// ImageRef is a validated image reference split into repository name and tag.
type ImageRef struct {
	// Name is the repository including any registry host, e.g.
	// "localhost:5001/helloagent".
	Name string
	// Tag defaults to "latest" when the reference carries none.
	Tag string
}

// String returns the canonical name:tag form.
func (r ImageRef) String() string { return r.Name + ":" + r.Tag }

// ParseImageRef strictly validates an image reference of the form
// [registry[:port]/]repo[/repo...][:tag]. Digests ("@sha256:...") are not
// accepted because a build always produces a new image. Errors wrap
// ErrInvalidInput.
func ParseImageRef(ref string) (ImageRef, error) {
	if ref == "" {
		return ImageRef{}, fmt.Errorf("%w: image reference is required", ErrInvalidInput)
	}
	if len(ref) > maxImageRefLength {
		return ImageRef{}, fmt.Errorf("%w: image reference is longer than %d characters", ErrInvalidInput, maxImageRefLength)
	}
	if strings.ContainsAny(ref, "@ \t\r\n") {
		return ImageRef{}, fmt.Errorf("%w: image reference must be registry/repo[:tag] without digests or whitespace", ErrInvalidInput)
	}

	name, tag := ref, defaultTag
	if colon := strings.LastIndex(ref, ":"); colon > strings.LastIndex(ref, "/") {
		name, tag = ref[:colon], ref[colon+1:]
		if !tagRe.MatchString(tag) || len(tag) > maxTagLength {
			return ImageRef{}, fmt.Errorf("%w: invalid image tag %q", ErrInvalidInput, tag)
		}
	}

	parts := strings.Split(name, "/")
	if len(parts) > 1 && looksLikeRegistryHost(parts[0]) {
		if err := validateRegistryHost(parts[0]); err != nil {
			return ImageRef{}, err
		}
		parts = parts[1:]
	}
	for _, p := range parts {
		if !pathComponentRe.MatchString(p) {
			return ImageRef{}, fmt.Errorf("%w: invalid repository path component %q", ErrInvalidInput, p)
		}
	}
	return ImageRef{Name: name, Tag: tag}, nil
}

// looksLikeRegistryHost mirrors Docker's rule: the first path element is a
// registry host when it has a "." or ":" or is "localhost".
func looksLikeRegistryHost(s string) bool {
	return strings.ContainsAny(s, ".:") || s == "localhost"
}

func validateRegistryHost(host string) error {
	h, port, hasPort := strings.Cut(host, ":")
	if hasPort && !portRe.MatchString(port) {
		return fmt.Errorf("%w: invalid registry port in %q", ErrInvalidInput, host)
	}
	for _, c := range strings.Split(h, ".") {
		if !domainComponentRe.MatchString(c) {
			return fmt.Errorf("%w: invalid registry host %q", ErrInvalidInput, host)
		}
	}
	return nil
}
