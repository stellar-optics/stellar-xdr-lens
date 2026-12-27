package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// envPayload reads an XDR payload from the environment variable name, as given
// to --flag. Its errors name the variable but never quote its value, which may
// be a secret when the wrong variable was named.
func envPayload(flag, name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("%w: --%s needs an environment variable name", lens.ErrInvalidArgument, flag)
	}
	value, ok := os.LookupEnv(name)
	if !ok {
		return "", fmt.Errorf("%w: --%s: environment variable %s is not set", lens.ErrInvalidArgument, flag, name)
	}
	value = strings.TrimSpace(value)
	switch value {
	case "":
		return "", fmt.Errorf("%w: --%s: environment variable %s is empty", lens.ErrInvalidArgument, flag, name)
	case stdinMarker:
		// A payload is data. Without this, "-" would make the command wait
		// on stdin.
		return "", fmt.Errorf("%w: --%s: environment variable %s holds no XDR payload", lens.ErrInvalidArgument, flag, name)
	}
	return value, nil
}

// payloadArg returns the positional payload of a single-input command, taking
// it from the environment when --env was given. Combining --env with another
// source is an error, because one of the two would be silently ignored.
func payloadArg(cmd *cobra.Command, args []string, file, envName string) (string, error) {
	arg := firstArg(args)
	// Changed, not a non-empty name: --env "$UNSET" must fail rather than
	// fall through to stdin.
	if !cmd.Flags().Changed("env") {
		return arg, nil
	}
	if arg != "" {
		return "", fmt.Errorf("%w: --env cannot be combined with a payload argument", lens.ErrInvalidArgument)
	}
	if file != "" {
		return "", fmt.Errorf("%w: --env cannot be combined with --file", lens.ErrInvalidArgument)
	}
	return envPayload("env", envName)
}

// diffOperand is one side of a diff: an argument that readOperand still has to
// resolve, or a payload already read from the environment. Keeping the two
// apart stops an environment value from being treated as a path.
type diffOperand struct {
	value   string
	fromEnv bool
}

// diffOperands lists the --env payloads, in flag order, followed by the
// positional operands.
func diffOperands(args, envNames []string) ([]diffOperand, error) {
	operands := make([]diffOperand, 0, len(envNames)+len(args))
	for _, name := range envNames {
		payload, err := envPayload("env", name)
		if err != nil {
			return nil, err
		}
		operands = append(operands, diffOperand{value: payload, fromEnv: true})
	}
	for _, arg := range args {
		operands = append(operands, diffOperand{value: arg})
	}
	return operands, nil
}

func (o diffOperand) read(stdin io.Reader, maxInputSize ...int64) (string, error) {
	if o.fromEnv {
		limit := inputSizeLimit(maxInputSize)
		if int64(len(o.value)) > limit {
			return "", fmt.Errorf("input exceeds maximum size of %d bytes", limit)
		}
		return o.value, nil
	}
	return readOperand(o.value, stdin, maxInputSize...)
}
