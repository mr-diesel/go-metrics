package config

import (
	"flag"
	"fmt"
	"os"
)

func ApplyEnvToFlag(envName, flagName string) error {
	if raw, ok := os.LookupEnv(envName); ok {
		if err := flag.Set(flagName, raw); err != nil {
			return fmt.Errorf("%s: %v", envName, err)
		}
	}
	return nil
}
