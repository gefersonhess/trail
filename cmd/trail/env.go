package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/gefersonhess/trail/internal/config"
	"github.com/gefersonhess/trail/internal/forge"
)

var errTokenEnvUnset = errors.New("the token's environment variable isn't set")

// envTokens are the tokens trail read from the environment variables its
// config names. Reading one removes it from trail's environment, so the
// programs trail starts (git, the language servers, the AI agent, the
// editor) don't inherit it.
type envTokens struct {
	mu     sync.Mutex
	values map[string]string
}

// takeEnvTokens reads, and removes, the variables of every host that signs
// in with one.
func takeEnvTokens(c config.Config) (*envTokens, error) {
	e := &envTokens{values: map[string]string{}}
	for _, h := range c.Hosts {
		if h.SignInWith() != config.SignInEnv {
			continue
		}
		if _, err := e.take(h.TokenEnv); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// take is the variable's value, read and removed the first time it's asked
// for, as for a host the settings screen adds later.
func (e *envTokens) take(name string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if v, ok := e.values[name]; ok {
		return v, nil
	}
	v := os.Getenv(name)
	if err := os.Unsetenv(name); err != nil {
		return "", fmt.Errorf("clearing a token's variable: %w", err)
	}
	e.values[name] = v
	return v, nil
}

func (e *envTokens) token(name string) forge.Token {
	return func(context.Context) (string, error) {
		v, err := e.take(name)
		if err != nil {
			return "", err
		}
		if v == "" {
			return "", fmt.Errorf("%w: %s", errTokenEnvUnset, name)
		}
		return v, nil
	}
}
