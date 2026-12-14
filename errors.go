package purifier

import "errors"

var (
	// ErrMissingConfig reports a missing PHP purifier application section.
	ErrMissingConfig = errors.New("missing purifier configuration")
	// ErrInvalidSetting reports an invalid PHP purifier setting or directive.
	ErrInvalidSetting = errors.New("invalid purifier setting")
	// ErrInvalidIframePattern reports an invalid PHP URI.SafeIframeRegexp.
	ErrInvalidIframePattern = errors.New("invalid iframe pattern")
	// ErrUnsupportedEncoding reports an unsupported PHP encoding or malformed legacy input.
	ErrUnsupportedEncoding = errors.New("unsupported purifier encoding")
	// ErrUnrepresentableOutput reports loss in PHP-style encoding conversion.
	ErrUnrepresentableOutput = errors.New("output does not fit configured encoding")
	// ErrFinalizedPolicy reports a mutation blocked by PHP's finalize option.
	ErrFinalizedPolicy = errors.New("purifier policy is finalized")
	// ErrResourceLimit reports that PHP-style purification exceeds a core resource budget.
	ErrResourceLimit = errors.New("purifier resource limit exceeded")
	// ErrUnstableFragment reports that PHP-style purification cannot produce a stable fragment.
	ErrUnstableFragment = errors.New("purifier fragment did not stabilize")
	// ErrHookRejected can be returned from the equivalent of PHP's clean callback.
	ErrHookRejected = errors.New("purifier configuration hook rejected the call")
)

// SettingError identifies a rejected PHP purifier setting.
type SettingError struct {
	// Key is the PHP setting or directive name.
	Key string
}

// Error describes the rejected PHP setting.
func (e *SettingError) Error() string { return ErrInvalidSetting.Error() + ": " + e.Key }

// Unwrap classifies the PHP setting error as ErrInvalidSetting.
func (e *SettingError) Unwrap() error { return ErrInvalidSetting }

func invalid(key string) error { return &SettingError{Key: key} }
