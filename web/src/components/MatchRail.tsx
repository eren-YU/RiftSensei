import {
  type ChangeEvent,
  type ReactElement,
  useCallback,
  useMemo,
  useRef,
  useState,
} from 'react';
import {
  Activity,
  Command,
  HelpCircle,
  PanelLeftClose,
  Radar,
  RefreshCw,
  Search,
  Settings,
  Swords,
  Upload,
  X,
} from 'lucide-react';
import type { EngineStatus, MatchSummary } from '../types/contracts';
import { isStaticDemo, resolveAssetUrl } from '../state/staticDemoAdapter';
import { formatClock } from '../utils/interp';

export interface MatchRailProps {
  status: EngineStatus | null;
  matches: MatchSummary[];
  selectedMatchId: string | null;
  railOpen: boolean;
  studioView?: 'stage' | 'evolution';
  onChangeStudioView?: (view: 'stage' | 'evolution') => void;
  onSelectMatch: (matchId: string) => void;
  onToggleRail: () => void;
  onOpenCmd: (tab?: 'ask' | 'rules') => void;
  onOpenSettings: () => void;
  onOpenScout?: () => void;
  onOpenShortcuts?: () => void;
  onImportMatch: (jsonText: string) => void | Promise<void>;
  onImportFile?: (file: File) => void | Promise<void>;
  onRefreshMatches?: () => void;
}

const MONO_FONT =
  'ui-monospace, SFMono-Regular, "SF Mono", Menlo, Monaco, Consolas, monospace';

function BrandMonogram(): ReactElement {
  return (
    <svg
      width="20"
      height="20"
      viewBox="0 0 20 20"
      fill="none"
      aria-hidden="true"
      style={{ flexShrink: 0 }}
    >
      <rect
        x="0.75"
        y="0.75"
        width="18.5"
        height="18.5"
        rx="5"
        fill="#16161A"
        stroke="rgba(255,255,255,0.14)"
        strokeWidth="1"
      />
      {/* Crisp geometric RS monogram */}
      <path
        d="M5.25 13.75V6.25H8.15C9.35 6.25 10.05 6.9 10.05 7.95C10.05 8.85 9.5 9.45 8.55 9.6L10.15 13.75M5.25 9.65H8.15"
        stroke="#FAFAFA"
        strokeWidth="1.25"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path
        d="M14.75 7.35C14.35 6.65 13.75 6.25 12.95 6.25C11.95 6.25 11.25 6.85 11.25 7.75C11.25 8.7 11.9 9.1 13.05 9.5C14.15 9.9 14.85 10.35 14.85 11.4C14.85 12.75 13.9 13.75 12.75 13.75C11.9 13.75 11.25 13.35 10.85 12.65"
        stroke="#A1A1AA"
        strokeWidth="1.2"
        strokeLinecap="round"
      />
    </svg>
  );
}

function getStatusMeta(status: EngineStatus | null): {
  isLive: boolean;
  dotColor: string;
  dotShadow: string;
  shortLabel: string;
  label: string;
} {
  if (isStaticDemo) {
    return {
      isLive: false,
      dotColor: '#A1A1AA',
      dotShadow: 'none',
      shortLabel: '静态演示',
      label: 'GitHub Pages 静态演示模式',
    };
  }
  if (!status) {
    return {
      isLive: false,
      dotColor: '#52525B',
      dotShadow: 'none',
      shortLabel: '连接中',
      label: '连接中',
    };
  }
  const isWatching = Boolean(status.lcuWatcherActive);
  const isLive =
    status.lcuConnected ||
    status.replayApiReady ||
    status.mode === 'live';
  if (isLive || isWatching) {
    return {
      isLive: true,
      dotColor: '#10B981',
      dotShadow: '0 0 8px rgba(16, 185, 129, 0.65)',
      shortLabel: isWatching && !status.lcuConnected ? 'LCU 热监听' : status.lcuConnected ? 'LCU 热监听' : 'Replay 就绪',
      label: status.replayApiReady
        ? `实时 · Replay 就绪${status.summonerName ? ` · ${status.summonerName}` : ''}`
        : status.lcuConnected
          ? `实时客户端已连接${status.summonerName ? ` · ${status.summonerName}` : ''}`
          : '后台热监听 League 客户端',
    };
  }
  return {
    isLive: false,
    dotColor: '#F59E0B',
    dotShadow: '0 0 6px rgba(245, 158, 11, 0.35)',
    shortLabel: '沙盒演示',
    label: '沙盒演示模式',
  };
}

export function MatchRail({
  status,
  matches,
  selectedMatchId,
  railOpen,
  studioView = 'stage',
  onChangeStudioView,
  onSelectMatch,
  onToggleRail,
  onOpenCmd,
  onOpenSettings,
  onOpenScout,
  onOpenShortcuts,
  onImportMatch,
  onImportFile,
  onRefreshMatches,
}: MatchRailProps): ReactElement {
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const [hoveredAction, setHoveredAction] = useState<string | null>(null);
  const [importError, setImportError] = useState<string | null>(null);
  const [searchOpen, setSearchOpen] = useState<boolean>(false);
  const [searchQuery, setSearchQuery] = useState<string>('');
  const [syncing, setSyncing] = useState<boolean>(false);
  const statusMeta = getStatusMeta(status);

  const showSearchInput = matches.length > 5 || searchOpen || searchQuery.length > 0;

  const filteredMatches = useMemo<MatchSummary[]>(() => {
    const q = searchQuery.trim().toLowerCase();
    if (!q) return matches;
    return matches.filter(
      (m) =>
        m.focalChampionCn.toLowerCase().includes(q) ||
        m.focalChampionKey.toLowerCase().includes(q) ||
        m.opponentChampionCn.toLowerCase().includes(q) ||
        m.opponentChampionKey.toLowerCase().includes(q) ||
        m.queueName.toLowerCase().includes(q),
    );
  }, [matches, searchQuery]);

  const handleImportClick = useCallback((): void => {
    setImportError(null);
    fileInputRef.current?.click();
  }, []);

  const handleRefreshClick = useCallback((): void => {
    if (!onRefreshMatches) return;
    setSyncing(true);
    onRefreshMatches();
    window.setTimeout(() => setSyncing(false), 620);
  }, [onRefreshMatches]);

  const handleToggleSearch = useCallback((): void => {
    setSearchOpen((prev) => {
      const next = !prev;
      if (next) {
        window.setTimeout(() => searchInputRef.current?.focus(), 0);
      } else {
        setSearchQuery('');
      }
      return next;
    });
  }, []);

  const handleFileChange = useCallback(
    async (e: ChangeEvent<HTMLInputElement>): Promise<void> => {
      const file = e.target.files?.[0];
      e.target.value = '';
      if (!file) return;
      try {
        if (onImportFile) {
          await onImportFile(file);
        } else {
          const text = await file.text();
          await onImportMatch(text);
        }
        setImportError(null);
      } catch (err: unknown) {
        const msg = err instanceof Error ? err.message : '导入失败';
        setImportError(msg.slice(0, 28));
        window.setTimeout(() => setImportError(null), 3200);
      }
    },
    [onImportFile, onImportMatch],
  );

  return (
    <aside
      className="match-rail"
      aria-label="对局列表"
      aria-hidden={!railOpen}
      style={{
        gridArea: 'rail',
        width: railOpen ? 'var(--rail-width, 216px)' : 0,
        minWidth: 0,
        height: '100%',
        background: 'var(--bg-surface, #101013)',
        borderRight: railOpen
          ? '1px solid var(--hairline, rgba(255, 255, 255, 0.07))'
          : '0 solid transparent',
        overflow: 'hidden',
        opacity: railOpen ? 1 : 0,
        pointerEvents: railOpen ? 'auto' : 'none',
        transition:
          'width 180ms var(--ease-out, cubic-bezier(0.16, 1, 0.3, 1)), opacity 160ms ease',
        display: 'flex',
        flexDirection: 'column',
        flexShrink: 0,
        userSelect: 'none',
        zIndex: 10,
      }}
    >
      <div
        style={{
          width: 216,
          minWidth: 216,
          height: '100%',
          display: 'flex',
          flexDirection: 'column',
        }}
      >
        {/* Whisper-thin brand header */}
        <header
          style={{
            height: 44,
            minHeight: 44,
            padding: '0 8px 0 12px',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            borderBottom: '1px solid rgba(255, 255, 255, 0.055)',
          }}
        >
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              gap: 8,
              minWidth: 0,
            }}
          >
            <BrandMonogram />
            <span
              style={{
                fontSize: 12.5,
                fontWeight: 600,
                letterSpacing: '-0.02em',
                color: '#FAFAFA',
                whiteSpace: 'nowrap',
              }}
            >
              RiftSensei
            </span>
            <span
              title={statusMeta.label}
              aria-label={statusMeta.label}
              style={{
                width: 6,
                height: 6,
                borderRadius: '9999px',
                background: statusMeta.dotColor,
                boxShadow: statusMeta.dotShadow,
                flexShrink: 0,
                opacity: statusMeta.isLive ? 1 : 0.78,
              }}
            />
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 1 }}>
            {matches.length <= 5 ? (
              <button
                type="button"
                onClick={handleToggleSearch}
                title="筛选对局"
                aria-label="筛选对局"
                onMouseEnter={() => setHoveredAction('search')}
                onMouseLeave={() => setHoveredAction(null)}
                style={{
                  width: 22,
                  height: 22,
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  borderRadius: 5,
                  border: 'none',
                  background:
                    hoveredAction === 'search' || searchOpen
                      ? 'rgba(255, 255, 255, 0.06)'
                      : 'transparent',
                  color:
                    hoveredAction === 'search' || searchOpen
                      ? '#FAFAFA'
                      : '#71717A',
                  cursor: 'pointer',
                  padding: 0,
                  transition: 'background 120ms ease, color 120ms ease',
                }}
              >
                <Search size={12.5} strokeWidth={1.5} />
              </button>
            ) : null}

            {onRefreshMatches ? (
              <button
                type="button"
                onClick={handleRefreshClick}
                title="同步最新对局"
                aria-label="同步最新对局"
                onMouseEnter={() => setHoveredAction('sync')}
                onMouseLeave={() => setHoveredAction(null)}
                style={{
                  width: 22,
                  height: 22,
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  borderRadius: 5,
                  border: 'none',
                  background:
                    hoveredAction === 'sync'
                      ? 'rgba(255, 255, 255, 0.06)'
                      : 'transparent',
                  color: hoveredAction === 'sync' ? '#FAFAFA' : '#71717A',
                  cursor: 'pointer',
                  padding: 0,
                  transition: 'background 120ms ease, color 120ms ease',
                }}
              >
                <RefreshCw
                  size={12.5}
                  strokeWidth={1.5}
                  className={syncing ? 'rs-spin' : undefined}
                />
              </button>
            ) : null}

            <button
              type="button"
              onClick={onToggleRail}
              title="收起侧栏 ([)"
              aria-label="收起侧栏"
              onMouseEnter={() => setHoveredAction('collapse')}
              onMouseLeave={() => setHoveredAction(null)}
              style={{
                width: 22,
                height: 22,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                borderRadius: 5,
                border: 'none',
                background:
                  hoveredAction === 'collapse'
                    ? 'rgba(255, 255, 255, 0.06)'
                    : 'transparent',
                color: hoveredAction === 'collapse' ? '#FAFAFA' : '#71717A',
                cursor: 'pointer',
                padding: 0,
                transition: 'background 120ms ease, color 120ms ease',
              }}
            >
              <PanelLeftClose size={13.5} strokeWidth={1.5} />
            </button>
          </div>
        </header>

        {/* Quiet live mode / AI readiness micro-strip */}
        <div
          style={{
            height: 24,
            minHeight: 24,
            padding: '0 12px',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            borderBottom: '1px solid rgba(255, 255, 255, 0.045)',
            fontSize: 10.5,
            color: '#71717A',
            letterSpacing: '0.01em',
          }}
        >
          <span
            title={statusMeta.label}
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 5,
              whiteSpace: 'nowrap',
            }}
          >
            <span
              aria-hidden="true"
              style={{
                width: 4.5,
                height: 4.5,
                borderRadius: '9999px',
                background: statusMeta.dotColor,
                opacity: 0.9,
              }}
            />
            <span>{statusMeta.shortLabel}</span>
          </span>

          {status?.byokConfigured ? (
            <span
              title={
                status.activeModel
                  ? `AI 已就绪 · ${status.activeModel}`
                  : 'AI 已就绪'
              }
              style={{
                display: 'inline-flex',
                alignItems: 'center',
                gap: 4,
                color: '#A1A1AA',
                whiteSpace: 'nowrap',
              }}
            >
              <span
                aria-hidden="true"
                style={{
                  width: 4.5,
                  height: 4.5,
                  borderRadius: '9999px',
                  background: '#10B981',
                }}
              />
              <span>AI 已就绪</span>
            </span>
          ) : null}
        </div>

        {/* Sleek stage / evolution segmented view switcher */}
        {onChangeStudioView ? (
          <div
            style={{
              padding: '6px 8px 4px',
              borderBottom: '1px solid rgba(255, 255, 255, 0.045)',
            }}
          >
            <div
              role="tablist"
              aria-label="主视图切换"
              style={{
                display: 'grid',
                gridTemplateColumns: '1fr 1fr',
                gap: 2,
                padding: 2,
                borderRadius: 6,
                background: 'rgba(255, 255, 255, 0.03)',
                border: '1px solid rgba(255, 255, 255, 0.06)',
              }}
            >
              <button
                type="button"
                role="tab"
                aria-selected={studioView === 'stage'}
                onClick={() => onChangeStudioView('stage')}
                style={{
                  height: 24,
                  borderRadius: 4,
                  border: 'none',
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  gap: 4,
                  fontSize: 11,
                  fontWeight: studioView === 'stage' ? 560 : 450,
                  background:
                    studioView === 'stage'
                      ? 'rgba(255, 255, 255, 0.1)'
                      : 'transparent',
                  color: studioView === 'stage' ? '#FAFAFA' : '#71717A',
                  cursor: 'pointer',
                  transition: 'background 120ms ease, color 120ms ease',
                }}
              >
                <Swords size={11.5} strokeWidth={1.5} />
                <span>单局沙盘</span>
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={studioView === 'evolution'}
                title="跨对局进化画像 (G)"
                onClick={() => onChangeStudioView('evolution')}
                style={{
                  height: 24,
                  borderRadius: 4,
                  border: 'none',
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  gap: 4,
                  fontSize: 11,
                  fontWeight: studioView === 'evolution' ? 560 : 450,
                  background:
                    studioView === 'evolution'
                      ? 'rgba(255, 255, 255, 0.1)'
                      : 'transparent',
                  color: studioView === 'evolution' ? '#FAFAFA' : '#71717A',
                  cursor: 'pointer',
                  transition: 'background 120ms ease, color 120ms ease',
                }}
              >
                <Activity size={11.5} strokeWidth={1.5} />
                <span>进化画像</span>
                <span
                  style={{
                    fontFamily: MONO_FONT,
                    fontSize: 9.5,
                    color: studioView === 'evolution' ? '#A1A1AA' : '#52525B',
                  }}
                >
                  G
                </span>
              </button>
            </div>
          </div>
        ) : null}

        {/* Ultra-minimal inline search filter */}
        {showSearchInput ? (
          <div
            style={{
              padding: '6px 8px 2px',
              position: 'relative',
            }}
          >
            <Search
              size={12}
              strokeWidth={1.5}
              style={{
                position: 'absolute',
                left: 16,
                top: 13,
                color: '#52525B',
                pointerEvents: 'none',
              }}
            />
            <input
              ref={searchInputRef}
              type="text"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="搜索英雄或模式"
              aria-label="搜索对局"
              style={{
                width: '100%',
                height: 26,
                padding: '0 22px 0 26px',
                borderRadius: 6,
                border: '1px solid rgba(255, 255, 255, 0.08)',
                background: 'rgba(255, 255, 255, 0.025)',
                color: '#FAFAFA',
                fontSize: 11.5,
                outline: 'none',
              }}
            />
            {searchQuery ? (
              <button
                type="button"
                onClick={() => setSearchQuery('')}
                aria-label="清除搜索"
                style={{
                  position: 'absolute',
                  right: 13,
                  top: 11,
                  width: 16,
                  height: 16,
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  border: 'none',
                  background: 'transparent',
                  color: '#71717A',
                  cursor: 'pointer',
                  padding: 0,
                }}
              >
                <X size={11} strokeWidth={1.5} />
              </button>
            ) : null}
          </div>
        ) : null}

        {/* Scrollable match list */}
        <nav
          aria-label="近期对局"
          className="rs-scroll"
          style={{
            flex: 1,
            minHeight: 0,
            overflowY: 'auto',
            overflowX: 'hidden',
            padding: '6px 6px',
            display: 'flex',
            flexDirection: 'column',
            gap: 2,
          }}
        >
          {filteredMatches.length === 0 ? (
            <div
              style={{
                flex: 1,
                display: 'flex',
                flexDirection: 'column',
                alignItems: 'center',
                justifyContent: 'center',
                gap: 8,
                padding: '24px 12px',
                color: '#52525B',
                fontSize: 12,
              }}
            >
              <span>{searchQuery ? '无匹配对局' : '暂无对局记录'}</span>
              {searchQuery ? (
                <button
                  type="button"
                  onClick={() => setSearchQuery('')}
                  style={{
                    border: '1px solid rgba(255, 255, 255, 0.09)',
                    background: 'rgba(255, 255, 255, 0.03)',
                    color: '#A1A1AA',
                    borderRadius: 6,
                    padding: '3px 10px',
                    fontSize: 11.5,
                    cursor: 'pointer',
                  }}
                >
                  清除筛选
                </button>
              ) : (
                <button
                  type="button"
                  onClick={handleImportClick}
                  style={{
                    border: '1px solid rgba(255, 255, 255, 0.09)',
                    background: 'rgba(255, 255, 255, 0.03)',
                    color: '#A1A1AA',
                    borderRadius: 6,
                    padding: '4px 10px',
                    fontSize: 11.5,
                    cursor: 'pointer',
                  }}
                >
                  导入 JSON
                </button>
              )}
            </div>
          ) : (
            filteredMatches.map((m) => {
              const isSelected = m.matchId === selectedMatchId;
              const isHovered = m.matchId === hoveredId;
              const outcomeColor = m.win
                ? '#10B981'
                : 'rgba(239, 68, 68, 0.85)';
              const tooltipText = `${m.win ? '胜' : '负'} · ${m.focalChampionCn} vs ${m.opponentChampionCn} · ${m.queueName}`;
              const focalIconUrl = resolveAssetUrl(
                `/api/assets/champion/${encodeURIComponent(m.focalChampionKey)}.png`,
              );
              const oppIconUrl = resolveAssetUrl(
                `/api/assets/champion/${encodeURIComponent(m.opponentChampionKey)}.png`,
              );

              return (
                <button
                  key={m.matchId}
                  type="button"
                  title={tooltipText}
                  aria-current={isSelected ? 'true' : undefined}
                  onClick={() => onSelectMatch(m.matchId)}
                  onMouseEnter={() => setHoveredId(m.matchId)}
                  onMouseLeave={() => setHoveredId(null)}
                  style={{
                    position: 'relative',
                    width: '100%',
                    height: 48,
                    minHeight: 48,
                    padding: '0 9px 0 11px',
                    borderRadius: 7,
                    border: 'none',
                    background: isSelected
                      ? 'rgba(255, 255, 255, 0.075)'
                      : isHovered
                        ? 'rgba(255, 255, 255, 0.035)'
                        : 'transparent',
                    boxShadow: isSelected
                      ? 'inset 0 0 0 1px rgba(255, 255, 255, 0.08)'
                      : 'none',
                    display: 'flex',
                    alignItems: 'center',
                    gap: 9,
                    cursor: 'pointer',
                    textAlign: 'left',
                    outline: 'none',
                    transition: 'background 120ms ease, box-shadow 120ms ease',
                  }}
                  onFocus={(e) => {
                    e.currentTarget.style.boxShadow =
                      'inset 0 0 0 1px rgba(250, 250, 250, 0.34)';
                  }}
                  onBlur={(e) => {
                    e.currentTarget.style.boxShadow = isSelected
                      ? 'inset 0 0 0 1px rgba(255, 255, 255, 0.08)'
                      : 'none';
                  }}
                >
                  {/* Win / Loss left hairline indicator */}
                  <span
                    aria-hidden="true"
                    style={{
                      position: 'absolute',
                      left: 3,
                      top: isSelected ? 8 : 11,
                      bottom: isSelected ? 8 : 11,
                      width: 2.5,
                      borderRadius: 2,
                      background: outcomeColor,
                      opacity: isSelected ? 1 : 0.85,
                      transition: 'top 120ms ease, bottom 120ms ease, opacity 120ms ease',
                    }}
                  />

                  {/* Champion circular avatar */}
                  <img
                    src={focalIconUrl}
                    alt={m.focalChampionCn}
                    width={28}
                    height={28}
                    loading="eager"
                    decoding="async"
                    draggable={false}
                    style={{
                      width: 28,
                      height: 28,
                      borderRadius: '9999px',
                      objectFit: 'cover',
                      background: '#16161A',
                      border: isSelected
                        ? '1px solid rgba(255, 255, 255, 0.22)'
                        : '1px solid rgba(255, 255, 255, 0.08)',
                      flexShrink: 0,
                      display: 'block',
                    }}
                  />

                  {/* Main match metadata */}
                  <div
                    style={{
                      flex: 1,
                      minWidth: 0,
                      display: 'flex',
                      flexDirection: 'column',
                      justifyContent: 'center',
                      gap: 2,
                    }}
                  >
                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 6,
                        minWidth: 0,
                      }}
                    >
                      <span
                        style={{
                          fontSize: 12.5,
                          fontWeight: isSelected ? 560 : 500,
                          color: isSelected ? '#FAFAFA' : '#D4D4D8',
                          letterSpacing: '-0.01em',
                          whiteSpace: 'nowrap',
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          lineHeight: 1.2,
                        }}
                      >
                        {m.focalChampionCn}
                      </span>

                      {/* Subtle opponent mark */}
                      <span
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: 3,
                          flexShrink: 0,
                          opacity: isSelected ? 0.92 : 0.62,
                        }}
                        aria-label={`对位 ${m.opponentChampionCn}`}
                      >
                        <span
                          style={{
                            fontSize: 9.5,
                            color: '#52525B',
                            letterSpacing: '0.01em',
                            lineHeight: 1,
                          }}
                        >
                          vs
                        </span>
                        <img
                          src={oppIconUrl}
                          alt={m.opponentChampionCn}
                          width={15}
                          height={15}
                          loading="eager"
                          decoding="async"
                          draggable={false}
                          style={{
                            width: 15,
                            height: 15,
                            borderRadius: '9999px',
                            objectFit: 'cover',
                            background: '#16161A',
                            border: '1px solid rgba(255, 255, 255, 0.08)',
                            display: 'block',
                          }}
                        />
                      </span>
                    </div>

                    <div
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        fontSize: 11,
                        lineHeight: 1.2,
                        fontVariantNumeric: 'tabular-nums',
                        color: isSelected ? '#A1A1AA' : '#71717A',
                      }}
                    >
                      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, whiteSpace: 'nowrap' }}>
                        <span>{m.kills}/{m.deaths}/{m.assists}</span>
                        {m.roflMetadataOnly ? (
                          <span
                            title="本地 .rofl 结算元数据（在线可补全走位）"
                            style={{
                              fontFamily: MONO_FONT,
                              fontSize: 9,
                              lineHeight: 1,
                              padding: '1.5px 3.5px',
                              borderRadius: 3,
                              border: '1px solid rgba(245, 158, 11, 0.28)',
                              background: 'rgba(245, 158, 11, 0.1)',
                              color: '#FBBF24',
                            }}
                          >
                            ROFL
                          </span>
                        ) : null}
                      </span>
                      <span
                        style={{
                          fontFamily: MONO_FONT,
                          fontSize: 10.5,
                          color: isSelected ? '#A1A1AA' : '#52525B',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        {formatClock(m.durationSec)}
                      </span>
                    </div>
                  </div>
                </button>
              );
            })
          )}
        </nav>

        {/* Bottom pinned minimal rail actions */}
        <footer
          style={{
            borderTop: '1px solid rgba(255, 255, 255, 0.06)',
            padding: '6px 6px 8px',
            display: 'flex',
            flexDirection: 'column',
            gap: 1,
          }}
        >
          {importError ? (
            <div
              role="alert"
              style={{
                padding: '3px 8px 5px',
                fontSize: 11,
                color: '#EF4444',
                whiteSpace: 'nowrap',
                overflow: 'hidden',
                textOverflow: 'ellipsis',
              }}
            >
              {importError}
            </div>
          ) : null}

          <input
            ref={fileInputRef}
            type="file"
            accept=".json,.rofl,application/json"
            onChange={handleFileChange}
            style={{ display: 'none' }}
          />

          {onOpenScout ? (
            <button
              type="button"
              onClick={onOpenScout}
              title="同大区召唤师侦察 (S)"
              onMouseEnter={() => setHoveredAction('scout')}
              onMouseLeave={() => setHoveredAction(null)}
              style={{
                height: 30,
                padding: '0 8px',
                borderRadius: 6,
                border: 'none',
                background:
                  hoveredAction === 'scout'
                    ? 'rgba(255, 255, 255, 0.055)'
                    : 'transparent',
                color: hoveredAction === 'scout' ? '#FAFAFA' : '#A1A1AA',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                fontSize: 12,
                cursor: 'pointer',
                transition: 'background 120ms ease, color 120ms ease',
              }}
            >
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                <Radar size={13.5} strokeWidth={1.5} />
                <span>侦察</span>
              </span>
              <kbd
                style={{
                  fontFamily: MONO_FONT,
                  fontSize: 10,
                  color: '#52525B',
                  letterSpacing: '0.02em',
                }}
              >
                S
              </kbd>
            </button>
          ) : null}

          <button
            type="button"
            onClick={() => onOpenCmd('ask')}
            onMouseEnter={() => setHoveredAction('cmd')}
            onMouseLeave={() => setHoveredAction(null)}
            style={{
              height: 30,
              padding: '0 8px',
              borderRadius: 6,
              border: 'none',
              background:
                hoveredAction === 'cmd'
                  ? 'rgba(255, 255, 255, 0.055)'
                  : 'transparent',
              color: hoveredAction === 'cmd' ? '#FAFAFA' : '#A1A1AA',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              fontSize: 12,
              cursor: 'pointer',
              transition: 'background 120ms ease, color 120ms ease',
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
              <Command size={13.5} strokeWidth={1.5} />
              <span>大脑</span>
            </span>
            <kbd
              style={{
                fontFamily: MONO_FONT,
                fontSize: 10,
                color: '#52525B',
                letterSpacing: '0.02em',
              }}
            >
              ⌘K
            </kbd>
          </button>

          <button
            type="button"
            onClick={handleImportClick}
            title="导入 .rofl 回放或 JSON 对局"
            onMouseEnter={() => setHoveredAction('import')}
            onMouseLeave={() => setHoveredAction(null)}
            style={{
              height: 30,
              padding: '0 8px',
              borderRadius: 6,
              border: 'none',
              background:
                hoveredAction === 'import'
                  ? 'rgba(255, 255, 255, 0.055)'
                  : 'transparent',
              color: hoveredAction === 'import' ? '#FAFAFA' : '#A1A1AA',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              fontSize: 12,
              cursor: 'pointer',
              transition: 'background 120ms ease, color 120ms ease',
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
              <Upload size={13.5} strokeWidth={1.5} />
              <span>导入</span>
            </span>
            <span style={{ fontFamily: MONO_FONT, fontSize: 9.5, color: '#52525B' }}>
              .rofl
            </span>
          </button>

          <div style={{ display: 'flex', alignItems: 'center', gap: 2 }}>
            <button
              type="button"
              onClick={onOpenSettings}
              onMouseEnter={() => setHoveredAction('settings')}
              onMouseLeave={() => setHoveredAction(null)}
              style={{
                flex: 1,
                height: 30,
                padding: '0 8px',
                borderRadius: 6,
                border: 'none',
                background:
                  hoveredAction === 'settings'
                    ? 'rgba(255, 255, 255, 0.055)'
                    : 'transparent',
                color: hoveredAction === 'settings' ? '#FAFAFA' : '#A1A1AA',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                fontSize: 12,
                cursor: 'pointer',
                transition: 'background 120ms ease, color 120ms ease',
              }}
            >
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
                <Settings size={13.5} strokeWidth={1.5} />
                <span>设置</span>
              </span>
              <kbd
                style={{
                  fontFamily: MONO_FONT,
                  fontSize: 10,
                  color: '#52525B',
                  letterSpacing: '0.02em',
                }}
              >
                ⌘,
              </kbd>
            </button>

            {onOpenShortcuts ? (
              <button
                type="button"
                onClick={onOpenShortcuts}
                title="快捷键速查 (?)"
                aria-label="快捷键速查"
                onMouseEnter={() => setHoveredAction('help')}
                onMouseLeave={() => setHoveredAction(null)}
                style={{
                  width: 28,
                  height: 30,
                  borderRadius: 6,
                  border: 'none',
                  background:
                    hoveredAction === 'help'
                      ? 'rgba(255, 255, 255, 0.055)'
                      : 'transparent',
                  color: hoveredAction === 'help' ? '#FAFAFA' : '#71717A',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  cursor: 'pointer',
                  padding: 0,
                  flexShrink: 0,
                  transition: 'background 120ms ease, color 120ms ease',
                }}
              >
                <HelpCircle size={13.5} strokeWidth={1.5} />
              </button>
            ) : null}
          </div>
        </footer>
      </div>
    </aside>
  );
}

export default MatchRail;
