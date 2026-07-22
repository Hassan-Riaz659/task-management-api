package handlers

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-playground/validator/v10"
)

// errAuthContextMissing indicates a route protected by
// middleware.RequireAuth was hit without the auth context being
// populated — a routing/wiring bug, never a client-caused condition.
var errAuthContextMissing = errors.New("handlers: authenticated user id missing from request context")

// formatBindingError turns a Gin/validator binding error into a single,
// readable message listing every failing field, instead of leaking the
// default Go validator error format (which is technically correct but
// unfriendly) straight to API consumers.
func formatBindingError(err error) string {
	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) {
		messages := make([]string, 0, len(verrs))
		for _, fe := range verrs {
			messages = append(messages, describeFieldError(fe))
		}
		return strings.Join(messages, "; ")
	}
	return err.Error()
}

func describeFieldError(fe validator.FieldError) string {
	field := strings.ToLower(fe.Field())
	switch fe.Tag() {
	case "required":
		return fmt.Sprintf("%s is required", field)
	case "email":
		return fmt.Sprintf("%s must be a valid email address", field)
	case "min":
		return fmt.Sprintf("%s must be at least %s characters long", field, fe.Param())
	case "max":
		return fmt.Sprintf("%s must be at most %s characters long", field, fe.Param())
	case "oneof":
		return fmt.Sprintf("%s must be one of: %s", field, fe.Param())
	default:
		return fmt.Sprintf("%s is invalid", field)
	}
}
