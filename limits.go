package purifier

// ResourceLimits bounds PHP-style purification. Start with DefaultResourceLimits().
type ResourceLimits struct {
	maxBytes, maxNodes, maxMarkup, maxTagAttrs, maxTotalAttrs, maxDepth int
}

// DefaultResourceLimits returns the standard budgets for PHP-style cleaning.
// For example, DefaultResourceLimits().WithMaxDepth(32) changes only depth.
func DefaultResourceLimits() ResourceLimits {
	return ResourceLimits{maxBytes, maxNodes, maxMarkup, maxTagAttrs, maxTotalAttrs, maxDepth}
}

func (l ResourceLimits) validate() error {
	ceiling := ResourceLimits{64 << 20, 1 << 20, 1 << 20, 4096, 1 << 20, 512}
	if l.maxBytes < 1 || l.maxBytes > ceiling.maxBytes {
		return invalid("resource_limits")
	}
	if l.maxNodes < 1 || l.maxNodes > ceiling.maxNodes {
		return invalid("resource_limits")
	}
	if l.maxMarkup < 1 || l.maxMarkup > ceiling.maxMarkup {
		return invalid("resource_limits")
	}
	if l.maxTagAttrs < 1 || l.maxTagAttrs > ceiling.maxTagAttrs {
		return invalid("resource_limits")
	}
	if l.maxTotalAttrs < 1 || l.maxTotalAttrs > ceiling.maxTotalAttrs {
		return invalid("resource_limits")
	}
	if l.maxDepth < 1 || l.maxDepth > ceiling.maxDepth {
		return invalid("resource_limits")
	}
	return nil
}

// WithMaxBytes sets the limit on bytes for input, output and value traversal for PHP-style cleaning.
// For example, l.WithMaxBytes(64) returns a copy. The valid range is 1 to 67108864.
func (l ResourceLimits) WithMaxBytes(n int) ResourceLimits { l.maxBytes = n; return l }

// MaxBytes reports the limit on bytes for input, output and value traversal for PHP-style cleaning.
// For example, DefaultResourceLimits().MaxBytes() gives the default.
func (l ResourceLimits) MaxBytes() int { return l.maxBytes }

// WithMaxNodes sets the limit on nodes per parse for PHP-style cleaning.
// For example, l.WithMaxNodes(64) returns a copy. The valid range is 1 to 1048576.
func (l ResourceLimits) WithMaxNodes(n int) ResourceLimits { l.maxNodes = n; return l }

// MaxNodes reports the limit on nodes per parse for PHP-style cleaning.
// For example, DefaultResourceLimits().MaxNodes() gives the default.
func (l ResourceLimits) MaxNodes() int { return l.maxNodes }

// WithMaxMarkup sets the limit on potential tag openers per pass for PHP-style cleaning.
// For example, l.WithMaxMarkup(64) returns a copy. The valid range is 1 to 1048576.
func (l ResourceLimits) WithMaxMarkup(n int) ResourceLimits { l.maxMarkup = n; return l }

// MaxMarkup reports the limit on potential tag openers per pass for PHP-style cleaning.
// For example, DefaultResourceLimits().MaxMarkup() gives the default.
func (l ResourceLimits) MaxMarkup() int { return l.maxMarkup }

// WithMaxTagAttrs sets the limit on attributes per tag for PHP-style cleaning.
// For example, l.WithMaxTagAttrs(64) returns a copy. The valid range is 1 to 4096.
func (l ResourceLimits) WithMaxTagAttrs(n int) ResourceLimits { l.maxTagAttrs = n; return l }

// MaxTagAttrs reports the limit on attributes per tag for PHP-style cleaning.
// For example, DefaultResourceLimits().MaxTagAttrs() gives the default.
func (l ResourceLimits) MaxTagAttrs() int { return l.maxTagAttrs }

// WithMaxTotalAttrs sets the limit on attributes per fragment for PHP-style cleaning.
// For example, l.WithMaxTotalAttrs(64) returns a copy. The valid range is 1 to 1048576.
func (l ResourceLimits) WithMaxTotalAttrs(n int) ResourceLimits { l.maxTotalAttrs = n; return l }

// MaxTotalAttrs reports the limit on attributes per fragment for PHP-style cleaning.
// For example, DefaultResourceLimits().MaxTotalAttrs() gives the default.
func (l ResourceLimits) MaxTotalAttrs() int { return l.maxTotalAttrs }

// WithMaxDepth sets the limit on HTML and value nesting depth for PHP-style cleaning.
// For example, l.WithMaxDepth(64) returns a copy. The valid range is 1 to 512.
func (l ResourceLimits) WithMaxDepth(n int) ResourceLimits { l.maxDepth = n; return l }

// MaxDepth reports the limit on HTML and value nesting depth for PHP-style cleaning.
// For example, DefaultResourceLimits().MaxDepth() gives the default.
func (l ResourceLimits) MaxDepth() int { return l.maxDepth }

// WithResourceLimits copies the PHP configuration with budgets checked by New.
// For example, cfg.WithResourceLimits(DefaultResourceLimits().WithMaxBytes(2048)).
func (c *Config) WithResourceLimits(l ResourceLimits) *Config {
	out := c.Clone()
	if out != nil {
		out.limits = l
	}
	return out
}

// ResourceLimits returns the PHP service configuration's budgets, as in cfg.ResourceLimits().
func (c *Config) ResourceLimits() ResourceLimits { return c.limits }

// WithResourceLimits copies the compiled PHP policy with validated budgets.
// For example, policy.WithResourceLimits(DefaultResourceLimits()) restores the defaults.
func (p *Policy) WithResourceLimits(l ResourceLimits) (*Policy, error) {
	if p == nil || !p.compiled {
		return nil, ErrMissingConfig
	}
	if err := l.validate(); err != nil {
		return nil, err
	}
	out := *p
	out.limits = l
	return &out, nil
}

// ResourceLimits reports the compiled PHP policy's budgets, as in policy.ResourceLimits().
func (p *Policy) ResourceLimits() ResourceLimits { return p.limits }

// ResourceLimits reports the PHP service's budgets, as in p.ResourceLimits().
func (p *Purifier) ResourceLimits() ResourceLimits { return p.config.limits }
