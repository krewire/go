package rules

import (
	"fmt"
	"reflect"
	"sync"
)

// Evaluator is a function that evaluates a validation rule against a reflect.Value.
// It returns true if validation failed, false if it passed, or an error if the rule/argument is malformed.
type Evaluator func(arg string, v reflect.Value) (failed bool, err error)

var (
	registryMu sync.RWMutex
	registry   = map[string]Evaluator{
		"required": EvalRequired,
		"min":      EvalMin,
		"max":      EvalMax,
		"len":      EvalLen,
		"email":    EvalEmail,
		"pattern":  EvalPattern,
		"oneof":    EvalOneof,
		"url":      EvalURL,
		"uuid":     EvalUUID,
		"slug":     EvalSlug,
		"alpha":    EvalAlpha,
		"alphanum": EvalAlphanum,
		"numeric":  EvalNumeric,
		"ip":       EvalIP,
		"gt":       EvalGT,
		"gte":      EvalGTE,
		"lt":       EvalLT,
		"lte":      EvalLTE,
	}
)

// Evaluate dispatches a rule evaluation by name.
func Evaluate(name, arg string, v reflect.Value) (bool, error) {
	registryMu.RLock()
	fn, ok := registry[name]
	registryMu.RUnlock()
	if !ok {
		return false, fmt.Errorf("unknown rule %q", name)
	}
	return fn(arg, v)
}

// Register registers or overrides a rule evaluator safely for concurrent use.
func Register(name string, fn Evaluator) {
	registryMu.Lock()
	registry[name] = fn
	registryMu.Unlock()
}
