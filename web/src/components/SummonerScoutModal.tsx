import {
  type FormEvent,
  useCallback,
  useEffect,
  useRef,
  useState,
} from 'react';
import {
  AlertCircle,
  ChevronRight,
  Crosshair,
  Info,
  Loader2,
  Search,
  WifiOff,
  X,
} from 'lucide-react';
import type {
  MatchSummary,
  SummonerRankedEntry,
  SummonerScoutResponse,
} from '../types/contracts';
import { resolveAssetUrl } from '../state/staticDemoAdapter';
import { formatClock } from '../utils/interp';

export interface SummonerScoutModalProps {
  open: boolean;
  initialQuery?: string;
  lcuConnected: boolean;
  isStaticDemo?: boolean;
  onClose: () => void;
  onSearchSummoner: (riotId: string) => Promise<SummonerScoutResponse>;
  onLoadScoutMatch: (match: MatchSummary, puuid: string) => Promise<void> | void;
}

function formatRankedChip(entry: SummonerRankedEntry): string {
  const tierRaw = (entry.tier ?? '').trim().toUpperCase();
  if (!tierRaw || tierRaw === 'UNRANKED' || !entry.tierCn) {
    return `${entry.queueLabelCn} · 未定级`;
  }
  const rank = entry.division ? `${entry.tierCn} ${entry.division}` : entry.tierCn;
  return `${entry.queueLabelCn} · ${rank} · ${entry.leaguePoints} LP · ${Math.round(entry.winRatePct)}%`;
}

function summonerInitial(name: string): string {
  const clean = name.trim();
  if (!clean) return '?';
  return clean.slice(0, 1).toUpperCase();
}

export function SummonerScoutModal({
  open,
  initialQuery,
  lcuConnected,
  isStaticDemo = false,
  onClose,
  onSearchSummoner,
  onLoadScoutMatch,
}: SummonerScoutModalProps) {
  const [query, setQuery] = useState('');
  const [searching, setSearching] = useState(false);
  const [loadingMatchId, setLoadingMatchId] = useState<string | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [result, setResult] = useState<SummonerScoutResponse | null>(null);

  const inputRef = useRef<HTMLInputElement | null>(null);
  const reqIdRef = useRef(0);
  const wasOpenRef = useRef(false);
  const searchFnRef = useRef(onSearchSummoner);
  searchFnRef.current = onSearchSummoner;

  const canQuery = lcuConnected && !isStaticDemo;

  const executeSearch = useCallback(
    async (rawRiotId: string) => {
      const cleaned = rawRiotId.trim();
      if (!cleaned) {
        setErrorMsg('请输入 Riot ID（例如 GameName#Tag）');
        return;
      }
      if (!canQuery) return;

      const reqId = ++reqIdRef.current;
      setSearching(true);
      setErrorMsg(null);
      setLoadingMatchId(null);

      try {
        const data = await searchFnRef.current(cleaned);
        if (reqId !== reqIdRef.current) return;
        setResult(data);
      } catch (err) {
        if (reqId !== reqIdRef.current) return;
        const msg = err instanceof Error ? err.message : '召唤师查询失败，请确认 ID 与大区';
        setErrorMsg(msg);
        setResult(null);
      } finally {
        if (reqId === reqIdRef.current) {
          setSearching(false);
        }
      }
    },
    [canQuery],
  );

  // Escape key closes modal (capture phase so lower overlays stay untouched)
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [open, onClose]);

  // Auto-focus & auto-search when opened with a non-empty initialQuery
  useEffect(() => {
    if (!open) {
      wasOpenRef.current = false;
      reqIdRef.current += 1;
      setSearching(false);
      setLoadingMatchId(null);
      return;
    }

    const justOpened = !wasOpenRef.current;
    wasOpenRef.current = true;
    const nextInitial = (initialQuery ?? '').trim();

    if (justOpened || nextInitial) {
      if (nextInitial) {
        setQuery(nextInitial);
      }
      setErrorMsg(null);
      if (canQuery) {
        window.requestAnimationFrame(() => {
          inputRef.current?.focus();
          inputRef.current?.select();
        });
        if (nextInitial) {
          void executeSearch(nextInitial);
        }
      }
    }
  }, [open, initialQuery, canQuery, executeSearch]);

  if (!open) return null;

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    void executeSearch(query);
  };

  const handleSelectMatch = async (match: MatchSummary) => {
    if (!result || loadingMatchId) return;
    setLoadingMatchId(match.matchId);
    setErrorMsg(null);
    try {
      await onLoadScoutMatch(match, result.puuid);
      onClose();
    } catch (err) {
      const msg = err instanceof Error ? err.message : '载入该对局失败，请稍后重试';
      setErrorMsg(msg);
    } finally {
      setLoadingMatchId(null);
    }
  };

  return (
    <div
      className="modal-backdrop centered"
      role="dialog"
      aria-modal="true"
      aria-label="同大区召唤师侦察"
      onClick={onClose}
    >
      <div
        className="cmd-palette"
        style={{
          maxWidth: 640,
          maxHeight: 'min(600px, 84vh)',
          background: 'var(--bg-glass-strong)',
        }}
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="modal-header">
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
            <Crosshair size={14} strokeWidth={1.5} style={{ color: 'var(--text-secondary)', flexShrink: 0 }} />
            <span style={{ fontSize: 13, fontWeight: 560, color: 'var(--text-primary)', whiteSpace: 'nowrap' }}>
              同大区召唤师侦察
            </span>
            <kbd className="kbd">S</kbd>
          </div>
          <button
            type="button"
            className="btn-icon"
            onClick={onClose}
            aria-label="关闭同大区召唤师侦察"
          >
            <X size={14} strokeWidth={1.5} />
          </button>
        </div>

        {/* Calm inline disclaimer strip */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 6,
            padding: '7px 14px',
            borderBottom: '1px solid var(--hairline-subtle)',
            background: 'rgba(255, 255, 255, 0.02)',
            color: 'var(--text-secondary)',
            fontSize: 11,
            lineHeight: 1.4,
            flexShrink: 0,
          }}
        >
          <Info size={12} strokeWidth={1.5} style={{ color: 'var(--text-muted)', flexShrink: 0 }} />
          <span>仅临时载入舞台复盘，不会混入个人对局列表或进化画像</span>
        </div>

        {/* Search row */}
        <form
          onSubmit={handleSubmit}
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 8,
            padding: '12px 14px',
            borderBottom: '1px solid var(--hairline-subtle)',
            flexShrink: 0,
          }}
        >
          <div style={{ position: 'relative', flex: 1, minWidth: 0 }}>
            <Search
              size={13}
              strokeWidth={1.5}
              style={{
                position: 'absolute',
                left: 10,
                top: '50%',
                transform: 'translateY(-50%)',
                color: 'var(--text-muted)',
                pointerEvents: 'none',
              }}
            />
            <input
              ref={inputRef}
              type="text"
              className="rs-input"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              disabled={!canQuery}
              placeholder="GameName#Tag"
              aria-label="输入召唤师 Riot ID"
              autoComplete="off"
              spellCheck={false}
              style={{
                height: 32,
                paddingLeft: 30,
                paddingRight: 10,
              }}
            />
          </div>
          <button
            type="submit"
            className="btn-primary"
            disabled={!canQuery || searching || !query.trim()}
            style={{ height: 32, padding: '0 14px', flexShrink: 0 }}
          >
            {searching ? (
              <>
                <Loader2 size={13} strokeWidth={1.5} className="rs-spin" />
                <span>查询中</span>
              </>
            ) : (
              <span>查询</span>
            )}
          </button>
        </form>

        {/* Body */}
        <div
          style={{
            display: 'flex',
            flexDirection: 'column',
            flex: 1,
            minHeight: 0,
            overflow: 'hidden',
          }}
        >
          {!canQuery ? (
            <div
              style={{
                display: 'flex',
                flexDirection: 'column',
                alignItems: 'center',
                justifyContent: 'center',
                gap: 8,
                padding: '44px 28px',
                textAlign: 'center',
              }}
            >
              <div
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                  width: 36,
                  height: 36,
                  borderRadius: 'var(--radius-full)',
                  background: 'rgba(255, 255, 255, 0.04)',
                  border: '1px solid var(--hairline)',
                  color: 'var(--text-muted)',
                }}
              >
                <WifiOff size={16} strokeWidth={1.5} />
              </div>
              <div style={{ fontSize: 12.5, fontWeight: 500, color: 'var(--text-primary)' }}>
                {isStaticDemo ? '静态演示模式不支持实时侦察' : '当前未连接本地英雄联盟客户端'}
              </div>
              <div style={{ maxWidth: 360, fontSize: 11.5, color: 'var(--text-secondary)', lineHeight: 1.55 }}>
                同大区实时查询需要已登录的本地 League 客户端（LCU）。连接后即可按{' '}
                <span className="mono" style={{ color: 'var(--text-primary)' }}>GameName#Tag</span>{' '}
                检索同区召唤师段位与近期 20 场对局，并临时载入舞台复盘。
              </div>
            </div>
          ) : (
            <>
              {/* Inline error notice */}
              {errorMsg && (
                <div
                  role="alert"
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    gap: 7,
                    margin: '10px 14px 0',
                    padding: '8px 10px',
                    borderRadius: 'var(--radius-sm)',
                    border: '1px solid rgba(239, 68, 68, 0.28)',
                    background: 'rgba(239, 68, 68, 0.09)',
                    color: '#fca5a5',
                    fontSize: 11.5,
                    flexShrink: 0,
                  }}
                >
                  <AlertCircle size={13} strokeWidth={1.5} style={{ flexShrink: 0 }} />
                  <span style={{ minWidth: 0, wordBreak: 'break-word' }}>{errorMsg}</span>
                </div>
              )}

              {/* Loading state without previous result */}
              {searching && !result && (
                <div
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    gap: 8,
                    padding: '48px 20px',
                    fontSize: 12,
                    color: 'var(--text-secondary)',
                  }}
                >
                  <Loader2 size={14} strokeWidth={1.5} className="rs-spin" />
                  <span>正在检索同大区召唤师战绩…</span>
                </div>
              )}

              {/* Initial calm empty prompt */}
              {!searching && !result && !errorMsg && (
                <div
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: 'center',
                    justifyContent: 'center',
                    gap: 6,
                    padding: '48px 28px',
                    textAlign: 'center',
                  }}
                >
                  <Search size={18} strokeWidth={1.5} style={{ color: 'var(--text-muted)', marginBottom: 2 }} />
                  <div style={{ fontSize: 12.5, fontWeight: 500, color: 'var(--text-primary)' }}>
                    输入 Riot ID 检索同大区对局
                  </div>
                  <div style={{ fontSize: 11.5, color: 'var(--text-secondary)' }}>
                    也可在按住 <kbd className="kbd">Tab</kbd> 实时面板时，悬停英雄名右侧点击放大镜快速侦察。
                  </div>
                </div>
              )}

              {/* Scout results */}
              {result && (
                <div
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    flex: 1,
                    minHeight: 0,
                    overflow: 'hidden',
                    opacity: searching ? 0.55 : 1,
                    transition: 'opacity var(--t-fast) var(--ease-out)',
                  }}
                >
                  {/* Profile header */}
                  <div
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      gap: 10,
                      padding: '12px 14px',
                      borderBottom: '1px solid var(--hairline-subtle)',
                      flexShrink: 0,
                    }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
                      <div
                        style={{
                          position: 'relative',
                          width: 36,
                          height: 36,
                          borderRadius: 'var(--radius-full)',
                          background: 'rgba(255, 255, 255, 0.06)',
                          border: '1px solid var(--hairline-strong)',
                          display: 'inline-flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                          fontSize: 14,
                          fontWeight: 600,
                          color: 'var(--text-primary)',
                          flexShrink: 0,
                        }}
                        aria-hidden="true"
                      >
                        {summonerInitial(result.summonerName)}
                      </div>

                      <div style={{ minWidth: 0, flex: 1 }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: 7, minWidth: 0 }}>
                          <span
                            className="selectable"
                            style={{
                              fontSize: 14,
                              fontWeight: 600,
                              color: 'var(--text-primary)',
                              whiteSpace: 'nowrap',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                            }}
                          >
                            {result.summonerName}
                          </span>
                          <span
                            className="mono"
                            style={{
                              fontSize: 10.5,
                              color: 'var(--text-secondary)',
                              padding: '1px 5px',
                              borderRadius: 'var(--radius-xs)',
                              border: '1px solid var(--hairline)',
                              background: 'rgba(255, 255, 255, 0.03)',
                              flexShrink: 0,
                            }}
                          >
                            Lv. {result.summonerLevel}
                          </span>
                          {result.sgpServerId && (
                            <span
                              className="mono"
                              style={{
                                fontSize: 10.5,
                                color: 'var(--text-muted)',
                                padding: '1px 5px',
                                borderRadius: 'var(--radius-xs)',
                                border: '1px solid var(--hairline-subtle)',
                                flexShrink: 0,
                              }}
                            >
                              {result.sgpServerId}
                            </span>
                          )}
                        </div>

                        {/* Ranked tier chips */}
                        <div
                          style={{
                            display: 'flex',
                            flexWrap: 'wrap',
                            alignItems: 'center',
                            gap: 6,
                            marginTop: 5,
                          }}
                        >
                          {result.ranked && result.ranked.length > 0 ? (
                            result.ranked.map((entry) => {
                              const isRanked =
                                Boolean(entry.tier) && entry.tier.toUpperCase() !== 'UNRANKED';
                              return (
                                <span
                                  key={entry.queueType}
                                  className="mono"
                                  style={{
                                    display: 'inline-flex',
                                    alignItems: 'center',
                                    height: 20,
                                    padding: '0 7px',
                                    borderRadius: 'var(--radius-xs)',
                                    border: isRanked
                                      ? '1px solid var(--hairline-strong)'
                                      : '1px solid var(--hairline-subtle)',
                                    background: isRanked
                                      ? 'rgba(255, 255, 255, 0.045)'
                                      : 'transparent',
                                    color: isRanked ? 'var(--text-primary)' : 'var(--text-muted)',
                                    fontSize: 10.5,
                                    whiteSpace: 'nowrap',
                                  }}
                                >
                                  {formatRankedChip(entry)}
                                </span>
                              );
                            })
                          ) : (
                            <span style={{ fontSize: 11, color: 'var(--text-muted)' }}>
                              暂无排位段位信息
                            </span>
                          )}
                        </div>
                      </div>
                    </div>
                  </div>

                  {/* Match list header */}
                  <div
                    style={{
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'space-between',
                      padding: '6px 14px',
                      fontSize: 10.5,
                      color: 'var(--text-muted)',
                      borderBottom: '1px solid var(--hairline-subtle)',
                      flexShrink: 0,
                    }}
                  >
                    <span>近期对局（点击临时载入舞台）</span>
                    <span className="mono">{result.matches.length} 场</span>
                  </div>

                  {/* Scrollable match list */}
                  <div
                    className="rs-scroll"
                    style={{
                      flex: 1,
                      minHeight: 0,
                      padding: '6px 8px 8px',
                      display: 'flex',
                      flexDirection: 'column',
                      gap: 2,
                    }}
                  >
                    {result.matches.length === 0 ? (
                      <div
                        style={{
                          padding: '28px 16px',
                          textAlign: 'center',
                          fontSize: 11.5,
                          color: 'var(--text-muted)',
                        }}
                      >
                        未获取到近期可复盘对局
                      </div>
                    ) : (
                      result.matches.slice(0, 20).map((match) => {
                        const isLoading = loadingMatchId === match.matchId;
                        const isDisabled = Boolean(loadingMatchId);
                        return (
                          <button
                            key={match.matchId}
                            type="button"
                            disabled={isDisabled}
                            onClick={() => void handleSelectMatch(match)}
                            style={{
                              position: 'relative',
                              display: 'grid',
                              gridTemplateColumns: '30px minmax(0, 1fr) 74px 48px 16px',
                              alignItems: 'center',
                              gap: 10,
                              width: '100%',
                              height: 48,
                              padding: '0 8px 0 12px',
                              borderRadius: 'var(--radius-sm)',
                              textAlign: 'left',
                              background: isLoading ? 'var(--bg-active)' : 'transparent',
                              transition: 'background-color var(--t-fast) var(--ease-out)',
                              flexShrink: 0,
                            }}
                            onMouseEnter={(e) => {
                              if (!isDisabled) {
                                e.currentTarget.style.backgroundColor = 'var(--bg-hover)';
                              }
                            }}
                            onMouseLeave={(e) => {
                              e.currentTarget.style.backgroundColor = isLoading
                                ? 'var(--bg-active)'
                                : 'transparent';
                            }}
                          >
                            {/* Win / Loss left accent stripe */}
                            <span
                              aria-hidden="true"
                              style={{
                                position: 'absolute',
                                left: 2,
                                top: 10,
                                bottom: 10,
                                width: 2,
                                borderRadius: 1,
                                background: match.win
                                  ? 'var(--accent-emerald)'
                                  : 'var(--accent-red)',
                                opacity: 0.85,
                              }}
                            />

                            {/* Champion icon */}
                            <img
                              src={resolveAssetUrl(
                                `/api/assets/champion/${encodeURIComponent(match.focalChampionKey)}.png`,
                              )}
                              alt={match.focalChampionCn}
                              width={30}
                              height={30}
                              loading="lazy"
                              draggable={false}
                              style={{
                                display: 'block',
                                width: 30,
                                height: 30,
                                borderRadius: 'var(--radius-full)',
                                objectFit: 'cover',
                                border: '1px solid var(--hairline-strong)',
                                background: 'var(--bg-elevated)',
                              }}
                            />

                            {/* Champion vs opponent + queue */}
                            <div style={{ minWidth: 0, display: 'flex', flexDirection: 'column', gap: 1 }}>
                              <div
                                style={{
                                  display: 'flex',
                                  alignItems: 'center',
                                  gap: 5,
                                  minWidth: 0,
                                  whiteSpace: 'nowrap',
                                  overflow: 'hidden',
                                  textOverflow: 'ellipsis',
                                }}
                              >
                                <span
                                  style={{
                                    fontSize: 12.5,
                                    fontWeight: 500,
                                    color: 'var(--text-primary)',
                                  }}
                                >
                                  {match.focalChampionCn}
                                </span>
                                {match.opponentChampionCn && (
                                  <>
                                    <span style={{ fontSize: 10.5, color: 'var(--text-muted)' }}>
                                      vs
                                    </span>
                                    <span style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                                      {match.opponentChampionCn}
                                    </span>
                                  </>
                                )}
                              </div>
                              <div
                                style={{
                                  display: 'flex',
                                  alignItems: 'center',
                                  gap: 6,
                                  fontSize: 10.5,
                                  color: 'var(--text-muted)',
                                  whiteSpace: 'nowrap',
                                  overflow: 'hidden',
                                  textOverflow: 'ellipsis',
                                }}
                              >
                                <span>{match.queueName || '召唤师峡谷'}</span>
                                <span>·</span>
                                <span style={{ color: match.win ? '#34d399' : '#f87171' }}>
                                  {match.win ? '胜' : '负'}
                                </span>
                              </div>
                            </div>

                            {/* K/D/A */}
                            <span
                              className="mono"
                              style={{
                                fontSize: 11.5,
                                color: 'var(--text-primary)',
                                textAlign: 'right',
                                whiteSpace: 'nowrap',
                              }}
                            >
                              {match.kills}/{match.deaths}/{match.assists}
                            </span>

                            {/* Duration */}
                            <span
                              className="mono"
                              style={{
                                fontSize: 11,
                                color: 'var(--text-secondary)',
                                textAlign: 'right',
                                whiteSpace: 'nowrap',
                              }}
                            >
                              {formatClock(match.durationSec)}
                            </span>

                            {/* Action / Loading icon */}
                            <span
                              style={{
                                display: 'inline-flex',
                                alignItems: 'center',
                                justifyContent: 'center',
                                color: isLoading ? 'var(--text-primary)' : 'var(--text-muted)',
                              }}
                            >
                              {isLoading ? (
                                <Loader2 size={13} strokeWidth={1.5} className="rs-spin" />
                              ) : (
                                <ChevronRight size={13} strokeWidth={1.5} />
                              )}
                            </span>
                          </button>
                        );
                      })
                    )}
                  </div>
                </div>
              )}
            </>
          )}
        </div>

        {/* Footer */}
        <div className="modal-footer">
          <span>载入的对局仅在当前会话舞台展示</span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
            <kbd className="kbd">Esc</kbd>
            <span>关闭</span>
          </span>
        </div>
      </div>
    </div>
  );
}

export default SummonerScoutModal;
