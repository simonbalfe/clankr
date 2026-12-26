import { useEffect, useRef, useState } from "react";
import {
  createRootRoute,
  createRoute,
  createRouter,
  Outlet,
  useNavigate,
  useParams,
  useRouterState,
  useSearch,
} from "@tanstack/react-router";
import { Activity, GitBranch, Globe, Minimize2, SlidersHorizontal, SquarePen, Terminal } from "lucide-react";
import {
  useBotEvents,
  useBotRuns,
  useBots,
  useBotThreads,
  useCompactThread,
  useRooms,
  useSendRun,
} from "./api/queries";
import type { DetailsTab } from "./api/types";
import { BrowserPane } from "./components/browser-pane";
import { ChatView, type ChatViewMode } from "./components/chat-view";
import { DetailsDrawer } from "./components/details-drawer";
import { RoomView } from "./components/room-view";
import { SessionsView } from "./components/sessions-view";
import { BotMark } from "./components/shared";
import { Sidebar } from "./components/sidebar";
import { TerminalPane } from "./components/terminal-pane";
import { TracesView } from "./components/traces-view";
import { ArtifactPane } from "./components/widget-frame";
import { Button } from "./components/ui/button";

type BotSearch = {
  thread?: string;
  details?: boolean;
  tab?: DetailsTab;
};

function parseBotSearch(raw: Record<string, unknown>): BotSearch {
  const tab = raw.tab;
  return {
    thread: typeof raw.thread === "string" ? raw.thread : undefined,
    details: raw.details === true || raw.details === "true" ? true : undefined,
    tab: tab === "bot" || tab === "auth" || tab === "tools" || tab === "triggers" || tab === "runs" ? tab : undefined,
  };
}

function RootShell() {
  const [showNewBot, setShowNewBot] = useState(false);
  const { botId, roomId, isSessions } = useRouterState({
    select: (s) => {
      const bm = s.location.pathname.match(/^\/bots\/([^/]+)/);
      const rm = s.location.pathname.match(/^\/rooms\/([^/]+)/);
      return {
        botId: bm ? decodeURIComponent(bm[1]) : undefined,
        roomId: rm ? decodeURIComponent(rm[1]) : undefined,
        isSessions: s.location.pathname === "/sessions",
      };
    },
  });

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setShowNewBot(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  return (
    <div className="flex h-screen w-screen overflow-hidden bg-white text-zinc-950">
      <Sidebar activeBotId={botId} activeRoomId={roomId} activeSessions={isSessions} showNewBot={showNewBot} setShowNewBot={setShowNewBot} />
      <Outlet />
    </div>
  );
}

function IndexRedirect() {
  const { data: bots = [], isLoading } = useBots();
  const navigate = useNavigate();

  useEffect(() => {
    if (bots.length > 0) {
      navigate({ to: "/bots/$botId", params: { botId: bots[0].id }, replace: true });
    }
  }, [bots, navigate]);

  return (
    <main className="flex flex-1 items-center justify-center bg-white text-xs text-zinc-500">
      {isLoading ? "Loading bots..." : "Create a bot to get started."}
    </main>
  );
}

function BotWorkspace({ mode }: { mode: "chat" | "traces" }) {
  const { botId } = useParams({ strict: false }) as { botId: string };
  const search = useSearch({ strict: false }) as BotSearch;
  const navigate = useNavigate();

  const { data: bots = [] } = useBots();
  const { data: threads = [] } = useBotThreads(botId);
  const { data: runs } = useBotRuns(botId);
  const compactThread = useCompactThread(botId);
  const sendRun = useSendRun(botId);
  const { events, thinkingLabel, setThinkingLabel } = useBotEvents(botId);
  const [artifact, setArtifact] = useState<{ html: string; title: string } | null>(null);
  const [showBrowser, setShowBrowser] = useState(false);
  const [showTerminal, setShowTerminal] = useState(false);
  const [viewMode, setViewMode] = useState<ChatViewMode>(() =>
    localStorage.getItem(`clankr-view-${botId}`) === "activity" ? "activity" : "chat"
  );

  useEffect(() => {
    setViewMode(localStorage.getItem(`clankr-view-${botId}`) === "activity" ? "activity" : "chat");
  }, [botId]);

  function changeViewMode(next: ChatViewMode) {
    setViewMode(next);
    localStorage.setItem(`clankr-view-${botId}`, next);
  }

  useEffect(() => {
    setArtifact(null);
    setShowBrowser(false);
    setShowTerminal(false);
  }, [botId, search.thread, mode]);

  const wasActiveRef = useRef(false);
  const hasActiveRun = Boolean(runs?.some((r) => r.status === "queued" || r.status === "running"));

  useEffect(() => {
    if (wasActiveRef.current && !hasActiveRun && thinkingLabel !== "Compacting context") {
      setThinkingLabel("");
    }
    wasActiveRef.current = hasActiveRun;
  }, [hasActiveRun, thinkingLabel, setThinkingLabel]);

  const bot = bots.find((b) => b.id === botId) ?? null;
  const showDetails = Boolean(search.details) && mode === "chat";
  const activeTab: DetailsTab = search.tab ?? "bot";

  const activeThreadId =
    search.thread === ""
      ? ""
      : search.thread ?? threads[0]?.id ?? "";

  useEffect(() => {
    if (!showDetails) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        navigate({
          to: "/bots/$botId",
          params: { botId },
          search: { thread: search.thread },
          replace: true,
        });
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [showDetails, botId, search.thread, navigate]);

  async function handleCompact() {
    if (!activeThreadId) return;
    setThinkingLabel("Compacting context");
    try {
      await compactThread.mutateAsync(activeThreadId);
    } finally {
      setThinkingLabel("");
    }
  }

  return (
    <>
      <main className="flex min-w-0 flex-1 flex-col overflow-hidden bg-white">
        <header className="flex h-11 shrink-0 items-center justify-between gap-2 border-b border-zinc-200 px-3.5">
          <div className="flex min-w-0 items-center gap-2.5">
            {bot && <BotMark name={bot.name} active />}
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <span className="truncate text-sm font-semibold text-zinc-950">
                  {bot ? bot.name : "Select a Bot"}
                </span>
                {bot?.repo && (
                  <span className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-zinc-50 px-1.5 py-0.5 font-mono text-[11px] text-zinc-600">
                    <GitBranch className="h-3 w-3 text-zinc-400" />
                    {bot.repo}
                  </span>
                )}
              </div>
              {bot && (
                <div className="truncate text-[11px] text-zinc-500">
                  {bot.role}
                </div>
              )}
            </div>
          </div>

          {bot && (
            <div className="flex shrink-0 items-center gap-1">
              {mode === "chat" && (
                <div className="mr-1 inline-flex h-9 items-center rounded-lg border border-zinc-200 bg-zinc-100 p-0.5 text-xs">
                  <button
                    type="button"
                    onClick={() => changeViewMode("chat")}
                    className={`h-8 rounded-md px-3 font-medium transition-colors cursor-pointer ${
                      viewMode === "chat" ? "bg-white text-zinc-950 shadow-2xs" : "text-zinc-600 hover:text-zinc-950"
                    }`}
                  >
                    Chat
                  </button>
                  <button
                    type="button"
                    onClick={() => changeViewMode("activity")}
                    className={`h-8 rounded-md px-3 font-medium transition-colors cursor-pointer ${
                      viewMode === "activity" ? "bg-white text-zinc-950 shadow-2xs" : "text-zinc-600 hover:text-zinc-950"
                    }`}
                  >
                    Activity
                  </button>
                </div>
              )}
              <Button
                type="button"
                variant="ghost"
                size="icon"
                title="New thread"
                aria-label="New"
                onClick={() =>
                  navigate({
                    to: "/bots/$botId",
                    params: { botId },
                    search: { thread: "" },
                  })
                }
              >
                <SquarePen className="h-4 w-4" />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                title="Compact context"
                aria-label="Compact"
                onClick={handleCompact}
                disabled={!activeThreadId || compactThread.isPending}
              >
                <Minimize2 className="h-4 w-4" />
              </Button>
              <Button
                type="button"
                variant={mode === "traces" ? "secondary" : "ghost"}
                size="icon"
                title="Traces"
                aria-label="Traces"
                onClick={() => {
                  if (mode === "traces") {
                    navigate({ to: "/bots/$botId", params: { botId }, search: { thread: search.thread } });
                  } else {
                    navigate({ to: "/bots/$botId/traces", params: { botId } });
                  }
                }}
              >
                <Activity className="h-4 w-4" />
              </Button>
              <Button
                type="button"
                variant={showTerminal ? "secondary" : "outline"}
                size="sm"
                title="Terminal"
                onClick={() => {
                  const next = !showTerminal;
                  setShowTerminal(next);
                  if (next) {
                    setShowBrowser(false);
                    setArtifact(null);
                    if (showDetails) {
                      navigate({ to: "/bots/$botId", params: { botId }, search: { thread: search.thread }, replace: true });
                    }
                  }
                }}
              >
                <Terminal className="h-3.5 w-3.5" />
                <span>Terminal</span>
              </Button>
              <Button
                type="button"
                variant={showBrowser ? "secondary" : "outline"}
                size="sm"
                title="Browser"
                onClick={() => {
                  const next = !showBrowser;
                  setShowBrowser(next);
                  if (next) {
                    setShowTerminal(false);
                    setArtifact(null);
                    if (showDetails) {
                      navigate({ to: "/bots/$botId", params: { botId }, search: { thread: search.thread }, replace: true });
                    }
                  }
                }}
              >
                <Globe className="h-3.5 w-3.5" />
                <span>Browser</span>
              </Button>
              <Button
                type="button"
                variant={showDetails ? "secondary" : "outline"}
                size="sm"
                title="Details"
                onClick={() => {
                  setArtifact(null);
                  setShowBrowser(false);
                  setShowTerminal(false);
                  navigate({
                    to: "/bots/$botId",
                    params: { botId },
                    search: showDetails
                      ? { thread: search.thread }
                      : { thread: search.thread, details: true, tab: activeTab },
                  });
                }}
              >
                <SlidersHorizontal className="h-3.5 w-3.5" />
                <span>Details</span>
              </Button>
            </div>
          )}
        </header>

        {!bot ? (
          <div className="flex flex-1 items-center justify-center text-xs text-zinc-500">Bot not found.</div>
        ) : mode === "traces" ? (
          <TracesView />
        ) : (
          <ChatView
            bot={bot}
            threadId={activeThreadId}
            viewMode={viewMode}
            onThreadCreated={(tid) =>
              navigate({
                to: "/bots/$botId",
                params: { botId },
                search: { ...search, thread: tid },
                replace: true,
              })
            }
            thinkingLabel={thinkingLabel}
            setThinkingLabel={setThinkingLabel}
            activeArtifactHtml={artifact?.html}
            onToggleArtifact={(html, title) => {
              if (artifact?.html === html) {
                setArtifact(null);
                return;
              }
              if (showDetails) {
                navigate({
                  to: "/bots/$botId",
                  params: { botId },
                  search: { thread: search.thread },
                  replace: true,
                });
              }
              setArtifact({ html, title });
            }}
          />
        )}
      </main>

      {bot && showTerminal && mode === "chat" && (
        <TerminalPane botId={bot.id} threadId={activeThreadId} onClose={() => setShowTerminal(false)} />
      )}

      {bot && showBrowser && !showTerminal && mode === "chat" && (
        <BrowserPane botId={bot.id} onClose={() => setShowBrowser(false)} />
      )}

      {bot && artifact && !showBrowser && !showTerminal && mode === "chat" && (
        <ArtifactPane
          title={artifact.title}
          html={artifact.html}
          onClose={() => setArtifact(null)}
          onSend={async (text) => {
            setThinkingLabel("Thinking");
            const run = await sendRun.mutateAsync({ thread_id: activeThreadId, prompt: text });
            if (run.thread_id && run.thread_id !== activeThreadId) {
              navigate({
                to: "/bots/$botId",
                params: { botId },
                search: { ...search, thread: run.thread_id },
                replace: true,
              });
            }
          }}
        />
      )}

      {bot && showDetails && !artifact && (
        <DetailsDrawer
          bot={bot}
          tab={activeTab}
          onTabChange={(tab) =>
            navigate({
              to: "/bots/$botId",
              params: { botId },
              search: { ...search, details: true, tab },
              replace: true,
            })
          }
          threadId={activeThreadId}
          onSelectThread={(tid) =>
            navigate({
              to: "/bots/$botId",
              params: { botId },
              search: { ...search, thread: tid },
            })
          }
          events={events}
        />
      )}
    </>
  );
}

const rootRoute = createRootRoute({ component: RootShell });

const indexRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/",
  component: IndexRedirect,
});

function BotChatPage() {
  return <BotWorkspace mode="chat" />;
}

function BotTracesPage() {
  return <BotWorkspace mode="traces" />;
}

function RoomPage() {
  const { roomId } = useParams({ strict: false }) as { roomId: string };
  const { data: rooms = [] } = useRooms();
  const room = rooms.find((r) => r.id === roomId);
  if (!room) {
    return (
      <main className="flex flex-1 items-center justify-center bg-white text-xs text-zinc-500">
        Group chat not found.
      </main>
    );
  }
  return <RoomView room={room} />;
}

const botChatRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/bots/$botId",
  validateSearch: parseBotSearch,
  component: BotChatPage,
});

const botTracesRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/bots/$botId/traces",
  component: BotTracesPage,
});

const roomRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/rooms/$roomId",
  component: RoomPage,
});

const sessionsRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/sessions",
  component: SessionsView,
});

const routeTree = rootRoute.addChildren([indexRoute, botChatRoute, botTracesRoute, roomRoute, sessionsRoute]);

export const router = createRouter({ routeTree });

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}
