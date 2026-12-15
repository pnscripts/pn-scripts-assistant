//go:build !windows && !darwin

package syslang

import "os"

func fromSystem() string { return fromEnv(os.Getenv) }
