package mcpreg

import (
	"errors"
	"os/exec"
	"reflect"
	"slices"
	"testing"

	"icontext/internal/config"
)

func TestEnvironmentIsRegistrationEnvironment(t *testing.T) {
	settings := config.DefaultClient()
	settings.Milvus = config.MilvusCredentials{User: "fake-user", Password: "fake-password"}
	environment, err := Environment(settings)
	if err != nil {
		t.Fatal(err)
	}
	args, err := registrationArgs(settings)
	if err != nil {
		t.Fatal(err)
	}
	var registered []string
	for index := 5; index < len(args) && args[index] == "-e"; index += 2 {
		registered = append(registered, args[index+1])
	}
	if !reflect.DeepEqual(registered, environment) {
		t.Fatal("indexing and registration environments differ")
	}
	environment[0] = "changed"
	fresh, _ := Environment(settings)
	if fresh[0] == "changed" {
		t.Fatal("environment is shared mutable state")
	}
}

func TestCheckRuntime(t *testing.T) {
	for _, missing := range []string{"", "node", "npx"} {
		t.Run(missing, func(t *testing.T) {
			var checked []string
			err := CheckRuntime(func(name string) (string, error) {
				checked = append(checked, name)
				if name == missing {
					return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
				}
				return name, nil
			})
			if missing == "" && err != nil || missing != "" && !errors.Is(err, ErrRuntimeNotFound) {
				t.Fatalf("missing %q: %v", missing, err)
			}
			if len(checked) == 0 {
				t.Fatal("runtime detection skipped")
			}
		})
	}
}

func TestExternalEmbeddingEnvironmentWithoutLocalListener(t *testing.T) {
	for _, baseURL := range []string{"http://127.0.0.1:11434/v1", "https://embed.example/custom/v1/"} {
		t.Run(baseURL, func(t *testing.T) {
			for _, listener := range []config.Listener{{Port: 8081}, {Port: 0}, {Port: 65536}} {
				settings := config.DefaultClient()
				settings.Embedding.BaseURL = " " + baseURL + " "
				settings.Embedding.APIKey = "custom-embedding-api-key"
				settings.Listeners["embed"] = listener
				environment, err := Environment(settings)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Contains(environment, "OPENAI_BASE_URL="+baseURL) || !slices.Contains(environment, "OPENAI_API_KEY=custom-embedding-api-key") {
					t.Fatal("external embedding endpoint or API key was changed")
				}
			}
			settings := config.DefaultClient()
			settings.Embedding.BaseURL = baseURL
			delete(settings.Listeners, "embed")
			if _, err := Environment(settings); err != nil {
				t.Fatalf("external embedding required a local listener: %v", err)
			}
			settings.Listeners["milvus"] = config.Listener{Port: 19530}
			if _, err := Environment(settings); err == nil {
				t.Fatal("external embedding allowed a disabled Milvus listener")
			}
		})
	}
}

func TestEmbeddingEnvironmentAPIKey(t *testing.T) {
	for _, apiKey := range []string{"", "local-tei", "custom-embedding-api-key"} {
		settings := config.DefaultClient()
		settings.Embedding.APIKey = apiKey
		environment, err := Environment(settings)
		if err != nil {
			t.Fatal(err)
		}
		want := apiKey
		if want == "" {
			want = "local-tei"
		}
		if !slices.Contains(environment, "OPENAI_API_KEY="+want) {
			t.Fatal("embedding API key was not passed to the MCP environment")
		}
	}
}
