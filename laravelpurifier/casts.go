package laravelpurifier

import (
	"context"

	"github.com/bowerbird-si/laravel-go-purifier"
)

// CleanHtml is PHP's CleanHtml cast. Call Get when reading a model field
// and Set before storing it.
type CleanHtml struct {
	selector *purifier.PolicySelector
}

// NewCleanHtml selects the optional policy passed to PHP's CleanHtml cast.
// For example, NewCleanHtml(purifier.SelectProfile("wiki")) uses the wiki policy.
func NewCleanHtml(sel *purifier.PolicySelector) CleanHtml {
	return CleanHtml{selector: sel}
}

// Get sanitizes a stored value like PHP's CleanHtml::get.
func (c CleanHtml) Get(p *purifier.Purifier, value any) (any, error) {
	if p == nil {
		return nil, purifier.ErrMissingConfig
	}
	return p.CleanValue(value, c.selector)
}

// Set sanitizes a value before storage like PHP's CleanHtml::set.
func (c CleanHtml) Set(p *purifier.Purifier, value any) (any, error) {
	if p == nil {
		return nil, purifier.ErrMissingConfig
	}
	return p.CleanValue(value, c.selector)
}

// GetContext performs PHP's CleanHtml::get with the app's purifier.
func (c CleanHtml) GetContext(ctx context.Context, value any) (any, error) {
	return c.Get(From(ctx), value)
}

// SetContext performs PHP's CleanHtml::set with the app's purifier.
func (c CleanHtml) SetContext(ctx context.Context, value any) (any, error) {
	return c.Set(From(ctx), value)
}

// CleanHtmlInput is PHP's CleanHtmlInput cast for sanitizing writes.
type CleanHtmlInput struct {
	cast CleanHtml
}

// NewCleanHtmlInput selects the optional policy passed to PHP's CleanHtmlInput
// cast. Pass nil for the app's default policy.
func NewCleanHtmlInput(sel *purifier.PolicySelector) CleanHtmlInput {
	return CleanHtmlInput{cast: NewCleanHtml(sel)}
}

// Get returns the stored value unchanged like PHP's CleanHtmlInput::get.
func (c CleanHtmlInput) Get(value any) any {
	return value
}

// Set sanitizes a value before storage like PHP's CleanHtmlInput::set.
func (c CleanHtmlInput) Set(p *purifier.Purifier, value any) (any, error) {
	return c.cast.Set(p, value)
}

// SetContext performs PHP's CleanHtmlInput::set with the app's purifier.
func (c CleanHtmlInput) SetContext(ctx context.Context, value any) (any, error) {
	return c.Set(From(ctx), value)
}

// CleanHtmlOutput is PHP's CleanHtmlOutput cast for sanitizing reads.
type CleanHtmlOutput struct {
	cast CleanHtml
}

// NewCleanHtmlOutput selects the optional policy passed to PHP's CleanHtmlOutput
// cast. Pass nil for the app's default policy.
func NewCleanHtmlOutput(sel *purifier.PolicySelector) CleanHtmlOutput {
	return CleanHtmlOutput{cast: NewCleanHtml(sel)}
}

// Get sanitizes a stored value like PHP's CleanHtmlOutput::get.
func (c CleanHtmlOutput) Get(p *purifier.Purifier, value any) (any, error) {
	return c.cast.Get(p, value)
}

// GetContext performs PHP's CleanHtmlOutput::get with the app's purifier.
func (c CleanHtmlOutput) GetContext(ctx context.Context, value any) (any, error) {
	return c.Get(From(ctx), value)
}

// Set returns the submitted value unchanged like PHP's CleanHtmlOutput::set.
func (c CleanHtmlOutput) Set(value any) any {
	return value
}
