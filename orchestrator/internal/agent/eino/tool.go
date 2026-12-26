package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
)

// tool.go builds the agent's tools from the Go type of their arguments, so that the
// schema the model reads and the arguments a tool decodes cannot drift apart.

// toolInfo describes a tool whose arguments are a T. A field without omitempty is
// required, and its jsonschema_description says what it is for.
func toolInfo[T any](name, desc string) *schema.ToolInfo {
	info, err := utils.GoStruct2ToolInfo[T](name, desc, utils.WithSchemaModifier(allowOtherFields))
	if err != nil {
		panic(fmt.Sprintf("tool %s: %v", name, err)) // only a type that has no schema
	}
	return info
}

// schemaOf is the schema of a T, for a field that accepts more than it asks for.
func schemaOf[T any]() *jsonschema.Schema {
	s := (&jsonschema.Reflector{Anonymous: true, DoNotReference: true, SchemaModifier: allowOtherFields}).Reflect(new(T))
	s.Version = "" // it stands inside another schema
	return s
}

// allowOtherFields drops "additionalProperties": false, which some model servers
// refuse. A field that a tool does not know is ignored.
func allowOtherFields(_ string, _ reflect.Type, _ reflect.StructTag, s *jsonschema.Schema) {
	s.AdditionalProperties = nil
}

// decoded is the arguments of one call, or why they could not be read.
type decoded[T any] struct {
	args T
	err  error
}

// newTool builds a tool. Arguments that are no valid JSON are told to the model: a
// mistake there costs one turn, not the task.
func newTool[T any](info *schema.ToolInfo, run func(context.Context, T) (string, error)) tool.InvokableTool {
	return newStrictTool(info, func(ctx context.Context, args T, err error) (string, error) {
		if err != nil {
			return fmt.Sprintf("invalid tool call arguments: %v", err), nil
		}
		return run(ctx, args)
	})
}

// newStrictTool is newTool for a tool that decides itself about unreadable arguments.
func newStrictTool[T any](info *schema.ToolInfo, run func(context.Context, T, error) (string, error)) tool.InvokableTool {
	return utils.NewTool(info, func(ctx context.Context, in decoded[T]) (string, error) {
		return run(ctx, in.args, in.err)
	}, utils.WithUnmarshalArguments(func(_ context.Context, arguments string) (any, error) {
		var in decoded[T]
		if arguments != "" { // how some models call a tool without arguments
			in.err = json.Unmarshal([]byte(arguments), &in.args)
		}
		return in, nil
	}))
}
