export type Bot = {
  id: string;
  name: string;
  role: string;
  provider: string;
  model: string;
  executor: string;
  memory: string;
  workdir: string;
  repo: string;
  status?: "idle" | "running" | "failed";
};

export type RepoNamespace = {
  namespace: string;
  repo_count: number;
};

export type ArtifactsRepo = {
  name: string;
  namespace?: string;
  default_branch: string;
  read_only: boolean;
  remote?: string;
};

export type SessionSummary = {
  request_id: string;
  bot_id: string;
  bot_name: string;
  bot_repo: string;
  thread_id: string;
  prompt: string;
  status: string;
  error?: string;
  final_answer?: string;
  task_count: number;
  created_at: number;
  updated_at: number;
};

export type ACPEvent = {
  id: number;
  task_id: string;
  kind: string;
  text: string;
  created_at: number;
};

export type SessionTask = {
  id: string;
  tool_name: string;
  args_json: string;
  status: string;
  result: string;
  error?: string;
  pid?: number;
  created_at: number;
  updated_at: number;
  acp_events?: ACPEvent[];
};

export type SessionDetail = {
  run: Run;
  bot: Bot;
  tasks: SessionTask[];
};

export type Thread = {
  id: string;
  bot_id: string;
  title: string;
  created_at: number;
};

export type Run = {
  request_id: string;
  bot_id: string;
  thread_id: string;
  prompt: string;
  status: string;
  final_answer: string;
  error?: string;
};

export type Message = {
  id: number;
  role: string;
  content: string;
  tool_call_id?: string;
  tool_calls?: { id: string; function: { name: string; arguments: string } }[];
};

export type Compaction = {
  id: number;
  summary: string;
  first_kept_message_id: number;
};

export type ThreadMessagesResponse = {
  messages: Message[];
  latest_compaction: Compaction | null;
};

export type LiveEvent = {
  kind: string;
  payload: string;
};

export type ProviderStatus = {
  id: string;
  label: string;
  status: string;
};

export type KeyStatus = {
  openrouter: boolean;
  gemini: boolean;
  openai?: boolean;
};

export type TraceSummary = {
  trace_id: string;
  root_name: string;
  agent_name: string;
  status: string;
  span_count: number;
  input_tokens: number;
  output_tokens: number;
  latency_ms: number;
  started_at: number;
};

export type OTelSpan = {
  span_id: string;
  trace_id: string;
  parent_span_id?: string;
  operation: string;
  name: string;
  agent_name?: string;
  provider?: string;
  model?: string;
  status: string;
  latency_ms: number;
  input_tokens: number;
  output_tokens: number;
  attributes: Record<string, unknown>;
  input_json?: string;
  output_json?: string;
  error?: string;
};

export type MCPServer = {
  name: string;
  url: string;
  has_token: boolean;
  enabled: boolean;
};

export type Skill = {
  name: string;
  description: string;
  body: string;
};

export type ModelOption = {
  id: string;
  name: string;
};

export type Webhook = {
  id: string;
  bot_id: string;
  name: string;
  prompt_template: string;
  new_thread: boolean;
  thread_id: string;
  enabled: boolean;
  last_fired_at: number;
  fire_count: number;
  created_at: number;
};

export type CreatedWebhook = {
  webhook: Webhook;
  secret: string;
  path: string;
};

export type CronJob = {
  id: string;
  bot_id: string;
  name: string;
  schedule: string;
  prompt: string;
  new_thread: boolean;
  thread_id: string;
  enabled: boolean;
  last_run_at: number;
  next_run_at: number;
  run_count: number;
  created_at: number;
};

export type Room = {
  id: string;
  name: string;
  member_ids: string[];
  created_at: number;
};

export type RoomMessage = {
  id: number;
  room_id: string;
  sender_kind: string;
  sender_id: string;
  sender_name: string;
  content: string;
  created_at: number;
};

export type DetailsTab = "bot" | "auth" | "tools" | "triggers" | "runs";

export const EXECUTOR_PRESETS = ["pi-acp", "agy acp", "gemini --acp"] as const;

export const PROVIDER_PRESETS = [
  { id: "pi-acp", label: "Pi Subscription (ACP)" },
  { id: "openrouter", label: "OpenRouter (300+ models)" },
  { id: "agy", label: "Antigravity (agy)" },
  { id: "gemini", label: "Gemini API ($100 credits)" },
  { id: "openai", label: "OpenAI API" },
] as const;

export const MODEL_SUGGESTIONS: Record<string, string[]> = {
  "pi-acp": [
    "google-ai-ultra/gemini-4-neon",
    "claude-bridge/claude-opus-5-5",
    "claude-bridge/claude-sonnet-5-5",
    "google-ai-ultra/gemini-4-carbon",
  ],
  agy: ["gemini-4-neon-medium", "gemini-4-neon-high", "gemini-4-hydrogen-medium"],
  openrouter: ["anthropic/claude-sonnet-4", "openai/gpt-4.1", "google/gemini-2.5-pro", "x-ai/grok-3", "deepseek/deepseek-r1"],
  gemini: ["gemini-2.5-flash", "gemini-2.5-pro"],
  openai: ["gpt-4.1", "gpt-4.1-mini", "o4-mini"],
};
