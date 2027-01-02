// tui.renderGenericProviderHelp
export const genericSchema = `{
  "providers": {
    "local": {
      "id": "openai-generic",
      "auth": { "method": "none" },
      "api_type": "openai-completions",
      "base_endpoint": "http://127.0.0.1:8000/v1",
      "models": {
        "local-model": {
          "id": "local-model",
          "name": "Local Model",
          "max_context_window": 64000,
          "max_output_tokens": 8192,
          "default_temperature": 0.2,
          "input_modality": ["text"],
          "output_modality": ["text"],
          "available_thinking": false,
          "thinking_levels": {}
        }
      }
    }
  }
}`;
