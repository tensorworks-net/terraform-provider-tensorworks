package provider

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// stringValidator checks a string against a pattern.
type stringValidator struct{ pattern, what string }

func (v stringValidator) Description(context.Context) string             { return "must be " + v.what }
func (v stringValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (v stringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !regexp.MustCompile(v.pattern).MatchString(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", fmt.Sprintf("%q must be %s", req.ConfigValue.ValueString(), v.what))
	}
}

// oneOf checks a string is one of a fixed set.
type oneOfValidator []string

func oneOf(values ...string) oneOfValidator { return oneOfValidator(values) }

func (v oneOfValidator) Description(context.Context) string {
	return "must be one of " + strings.Join(v, ", ")
}
func (v oneOfValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (v oneOfValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !slices.Contains(v, req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", fmt.Sprintf("%q must be one of %s", req.ConfigValue.ValueString(), strings.Join(v, ", ")))
	}
}

// intBetween checks a number's range.
type intBetween struct{ min, max int64 }

func (v intBetween) Description(context.Context) string {
	return fmt.Sprintf("must be between %d and %d", v.min, v.max)
}
func (v intBetween) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (v intBetween) ValidateInt64(_ context.Context, req validator.Int64Request, resp *validator.Int64Response) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if n := req.ConfigValue.ValueInt64(); n < v.min || n > v.max {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid value", fmt.Sprintf("%d must be between %d and %d", n, v.min, v.max))
	}
}

var colors = []string{"tomato", "flamingo", "tangerine", "banana", "sage", "basil", "peacock", "blueberry", "lavender", "grape", "graphite"}
