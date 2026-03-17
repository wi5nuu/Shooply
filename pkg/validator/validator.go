package validator

import (
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
)

var validate *validator.Validate

func init() {
	validate = validator.New()
	// Use JSON field names in error messages
	validate.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name := strings.SplitN(fld.Tag.Get("json"), ",", 2)[0]
		if name == "-" {
			return ""
		}
		return name
	})
}

// Validate validates a struct and returns a structured AppError on failure.
func Validate(s any) error {
	if err := validate.Struct(s); err != nil {
		var details []apperrors.ValidationDetail
		for _, e := range err.(validator.ValidationErrors) {
			details = append(details, apperrors.ValidationDetail{
				Field:   e.Field(),
				Message: fieldErrorMessage(e),
			})
		}
		return apperrors.NewValidationError(details)
	}
	return nil
}

func fieldErrorMessage(e validator.FieldError) string {
	switch e.Tag() {
	case "required":
		return "This field is required"
	case "email":
		return "Must be a valid email address"
	case "min":
		return "Value is too short (min: " + e.Param() + ")"
	case "max":
		return "Value is too long (max: " + e.Param() + ")"
	case "gte":
		return "Value must be greater than or equal to " + e.Param()
	case "lte":
		return "Value must be less than or equal to " + e.Param()
	case "oneof":
		return "Must be one of: " + e.Param()
	case "url":
		return "Must be a valid URL"
	case "uuid":
		return "Must be a valid UUID"
	case "uuid4":
		return "Must be a valid UUID v4"
	case "alphanum":
		return "Must contain only alphanumeric characters"
	case "numeric":
		return "Must be a numeric value"
	default:
		return "Invalid value for field " + e.Field()
	}
}

// ValidateVar validates a single variable against a tag.
func ValidateVar(field any, tag string) error {
	return validate.Var(field, tag)
}
