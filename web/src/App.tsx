import { type DragEvent, type ReactElement, useCallback, useRef, useState } from 'react';
import { AlertCircle, Loader2, PanelLeftOpen, RefreshCw, Upload } from 'lucide-react';
import { ByokSettingsModal } from './components/ByokSettingsModal';
import { CommandBrainModal } from './components/CommandBrainModal';
import { EvolutionStageView } from './components/EvolutionStageView';
import { FinalCutTimeline } from './components/FinalCutTimeline';
import { MatchRail } from './components/MatchRail';
import { OnboardingHintPill, ShortcutHelpModal } from './components/ShortcutHelpModal';
import { SpatialRiftStage } from './components/SpatialRiftStage';
import { SummonerScoutModal } from './components/SummonerScoutModal';
import { TabScoreboardOverlay } from './components/TabScoreboardOverlay';
import { useStudioStore } from './state/useStudioStore';

export default function App(): ReactElement {
  const store = useStudioStore();
  const [dragActive, setDragActive] = useState<boolean>(false);
  const dragDepthRef = useRef<number>(0);

  const {
    selectMatch,
    refreshMatches,
    setCmdOpen,
    setSettingsOpen,
    setShortcutsOpen,
    setStudioView,
    toggleStudioView,
    togglePlay,
    toggleTabHud,
    toggleTerrainMode,
    toggleFogOfWar,
    openScout,
    setScoutOpen,
    toggleRail,
    jumpToPivot,
    setFocusParticipantId,
    focusParticipantId,
    importMatchJson,
    importMatchFile,
    jumpToMatchMoment,
    runBatchAudit,
    sendChat,
    seekTo,
    seekDirector,
    setIsPlaying,
    toggleDirectorFollow,
    inspectCurrentFrameWithAI,
    runSemanticAudit,
    shutdownEngine,
    refreshAll,
  } = store;

  const handleSelectMatch = useCallback(
    (matchId: string) => {
      if (store.studioView === 'evolution') {
        setStudioView('stage');
      }
      void selectMatch(matchId);
    },
    [selectMatch, setStudioView, store.studioView],
  );

  const handleRefreshMatches = useCallback(() => {
    void refreshMatches();
  }, [refreshMatches]);

  const handleOpenSettings = useCallback(() => {
    setCmdOpen(false);
    setShortcutsOpen(false);
    setSettingsOpen(true);
  }, [setCmdOpen, setSettingsOpen, setShortcutsOpen]);

  const handleOpenShortcuts = useCallback(() => {
    setCmdOpen(false);
    setSettingsOpen(false);
    setShortcutsOpen(true);
  }, [setCmdOpen, setSettingsOpen, setShortcutsOpen]);

  const handleImportMatch = useCallback(
    async (jsonText: string): Promise<void> => {
      await importMatchJson(jsonText);
    },
    [importMatchJson],
  );

  const handleImportFile = useCallback(
    async (file: File): Promise<void> => {
      await importMatchFile(file);
    },
    [importMatchFile],
  );

  const handleDragEnter = useCallback((e: DragEvent<HTMLElement>) => {
    if (!e.dataTransfer?.types?.includes('Files')) return;
    e.preventDefault();
    dragDepthRef.current += 1;
    setDragActive(true);
  }, []);

  const handleDragOver = useCallback((e: DragEvent<HTMLElement>) => {
    if (!e.dataTransfer?.types?.includes('Files')) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'copy';
  }, []);

  const handleDragLeave = useCallback((e: DragEvent<HTMLElement>) => {
    if (!e.dataTransfer?.types?.includes('Files')) return;
    e.preventDefault();
    dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
    if (dragDepthRef.current === 0) {
      setDragActive(false);
    }
  }, []);

  const handleDrop = useCallback(
    (e: DragEvent<HTMLElement>) => {
      if (!e.dataTransfer?.files?.length) return;
      e.preventDefault();
      dragDepthRef.current = 0;
      setDragActive(false);
      const file = e.dataTransfer.files[0];
      if (file) {
        void importMatchFile(file);
      }
    },
    [importMatchFile],
  );

  const handleShortcutAction = useCallback(
    (actionId: string) => {
      switch (actionId) {
        case 'toggle_play':
          togglePlay();
          break;
        case 'jump_pivot_1':
          setStudioView('stage');
          jumpToPivot(1);
          break;
        case 'toggle_tab':
          toggleTabHud();
          break;
        case 'toggle_evolution':
          toggleStudioView();
          break;
        case 'toggle_terrain':
          toggleTerrainMode();
          break;
        case 'toggle_fog':
          setStudioView('stage');
          toggleFogOfWar();
          break;
        case 'open_scout':
          openScout('');
          break;
        case 'toggle_rail':
          toggleRail();
          break;
        case 'seek_director':
          void seekDirector();
          break;
        case 'inspect_frame':
          void inspectCurrentFrameWithAI();
          break;
        case 'run_audit':
          void runSemanticAudit();
          break;
        case 'open_cmd':
          setSettingsOpen(false);
          setCmdOpen(true);
          break;
        case 'open_settings':
          setCmdOpen(false);
          setSettingsOpen(true);
          break;
        default:
          break;
      }
    },
    [
      inspectCurrentFrameWithAI,
      jumpToPivot,
      openScout,
      runSemanticAudit,
      seekDirector,
      setCmdOpen,
      setSettingsOpen,
      setStudioView,
      toggleFogOfWar,
      togglePlay,
      toggleRail,
      toggleStudioView,
      toggleTabHud,
      toggleTerrainMode,
    ],
  );

  const handleJumpToMoment = useCallback(
    (matchId: string, timestampSec: number) => {
      void jumpToMatchMoment(matchId, timestampSec);
    },
    [jumpToMatchMoment],
  );

  const handleBatchAudit = useCallback(
    (matchIds: string[]) => {
      void runBatchAudit(matchIds);
    },
    [runBatchAudit],
  );

  const handleSendChat = useCallback(
    async (text: string): Promise<void> => {
      await sendChat(text);
    },
    [sendChat],
  );

  const handleSeekTimestamp = useCallback(
    (timestampSec: number) => {
      setIsPlaying(false);
      seekTo(timestampSec);
      setCmdOpen(false);
      void seekDirector(timestampSec, 0.5);
    },
    [seekDirector, seekTo, setCmdOpen, setIsPlaying],
  );

  const handleSeekDirector = useCallback(
    (overrideSec?: number, overrideSpeed?: number) => {
      void seekDirector(overrideSec, overrideSpeed);
    },
    [seekDirector],
  );

  const handleRunAudit = useCallback(() => {
    void runSemanticAudit();
  }, [runSemanticAudit]);

  const handleToggleDirectorFollow = useCallback(() => {
    void toggleDirectorFollow();
  }, [toggleDirectorFollow]);

  const handleInspectFrame = useCallback(() => {
    void inspectCurrentFrameWithAI();
  }, [inspectCurrentFrameWithAI]);

  const handleShutdownEngine = useCallback(async (): Promise<void> => {
    await shutdownEngine();
  }, [shutdownEngine]);

  const handleSelectParticipant = useCallback(
    (participantId: number) => {
      setFocusParticipantId(focusParticipantId === participantId ? null : participantId);
    },
    [focusParticipantId, setFocusParticipantId],
  );

  const showBlockingFallback = !store.detail && (store.loading || store.error !== null);

  return (
    <main
      className={`studio-shell${store.railOpen ? '' : ' rail-collapsed'}`}
      onDragEnter={handleDragEnter}
      onDragOver={handleDragOver}
      onDragLeave={handleDragLeave}
      onDrop={handleDrop}
      style={{ position: 'relative' }}
    >
      <MatchRail
        status={store.status}
        matches={store.matches}
        selectedMatchId={store.selectedMatchId}
        railOpen={store.railOpen}
        studioView={store.studioView}
        onChangeStudioView={store.setStudioView}
        onSelectMatch={handleSelectMatch}
        onToggleRail={store.toggleRail}
        onOpenCmd={store.openCmd}
        onOpenSettings={handleOpenSettings}
        onOpenScout={() => openScout('')}
        onOpenShortcuts={handleOpenShortcuts}
        onImportMatch={handleImportMatch}
        onImportFile={handleImportFile}
        onRefreshMatches={handleRefreshMatches}
      />

      {store.studioView === 'evolution' ? (
        <EvolutionStageView
          evolution={store.evolution}
          loading={store.evolutionLoading}
          terrainMode={store.terrainMode}
          railOpen={store.railOpen}
          byokConfigured={Boolean(store.status?.byokConfigured)}
          batchAuditing={store.batchAuditing}
          batchAuditProgress={store.batchAuditProgress}
          onToggleRail={store.toggleRail}
          onBackToStage={() => setStudioView('stage')}
          onJumpToMoment={handleJumpToMoment}
          onSelectMatch={handleSelectMatch}
          onBatchAudit={handleBatchAudit}
          onSavePracticeRule={(r) => store.saveRule({ ...r, enabled: true })}
          onOpenSettings={handleOpenSettings}
        />
      ) : (
        <>
          {showBlockingFallback ? (
            <section
              className="stage-pane"
              aria-label="召唤师峡谷空间舞台"
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
              }}
            >
              {!store.railOpen ? (
                <button
                  type="button"
                  onClick={store.toggleRail}
                  title="展开侧栏 ([)"
                  aria-label="展开侧栏"
                  className="btn-icon"
                  style={{
                    position: 'absolute',
                    top: 10,
                    left: 14,
                    width: 26,
                    height: 26,
                    border: '1px solid rgba(255, 255, 255, 0.08)',
                    background: 'rgba(16, 16, 19, 0.72)',
                  }}
                >
                  <PanelLeftOpen size={14} strokeWidth={1.5} />
                </button>
              ) : null}

              {store.error ? (
                <div
                  role="alert"
                  style={{
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: 'center',
                    gap: 12,
                    maxWidth: 360,
                    padding: '20px 24px',
                    borderRadius: 12,
                    border: '1px solid rgba(255, 255, 255, 0.08)',
                    background: 'rgba(16, 16, 19, 0.82)',
                    textAlign: 'center',
                  }}
                >
                  <AlertCircle
                    size={18}
                    strokeWidth={1.5}
                    style={{ color: '#EF4444' }}
                  />
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                    <span style={{ fontSize: 13, fontWeight: 500, color: '#FAFAFA' }}>
                      对局数据加载失败
                    </span>
                    <span
                      style={{
                        fontSize: 12,
                        color: '#A1A1AA',
                        wordBreak: 'break-word',
                      }}
                    >
                      {store.error}
                    </span>
                  </div>
                  <button
                    type="button"
                    className="btn-hairline"
                    onClick={() => {
                      void refreshAll();
                    }}
                  >
                    <RefreshCw size={12} strokeWidth={1.5} />
                    <span>重试连接</span>
                  </button>
                </div>
              ) : (
                <div
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 8,
                    color: '#A1A1AA',
                    fontSize: 12.5,
                  }}
                >
                  <Loader2 size={14} strokeWidth={1.5} className="rs-spin" />
                  <span>正在载入对局时空数据</span>
                </div>
              )}
            </section>
          ) : (
            <div
              style={{
                gridArea: 'stage',
                position: 'relative',
                display: 'flex',
                minWidth: 0,
                minHeight: 0,
                width: '100%',
                height: '100%',
              }}
            >
              <SpatialRiftStage
                status={store.status}
                detail={store.detail}
                currentSec={store.currentSec}
                selectedPivot={store.selectedPivot}
                customVectors={store.customVectors}
                focusParticipantId={store.focusParticipantId}
                onFocusParticipant={store.setFocusParticipantId}
                onSeekDirector={handleSeekDirector}
                directorToast={store.directorToast}
                onClearVectors={store.clearVectors}
                onToggleRail={store.toggleRail}
                railOpen={store.railOpen}
                terrainMode={store.terrainMode}
                onToggleTerrainMode={store.toggleTerrainMode}
                fogOfWar={store.fogOfWar}
                onToggleFogOfWar={store.toggleFogOfWar}
                matchupPartnerId={store.matchupPartnerId}
                onSelectMatchupPartner={store.setMatchupPartnerId}
                frameAnalysis={store.frameAnalysis}
                frameAnalyzing={store.frameAnalyzing}
                frameError={store.frameError}
                onInspectFrame={handleInspectFrame}
                onClearFrameAnalysis={store.clearFrameAnalysis}
              />

              <OnboardingHintPill onOpenHelp={handleOpenShortcuts} />

              {store.loading ? (
                <div
                  style={{
                    position: 'absolute',
                    top: 46,
                    left: '50%',
                    transform: 'translateX(-50%)',
                    zIndex: 8,
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 7,
                    height: 26,
                    padding: '0 10px',
                    borderRadius: 9999,
                    border: '1px solid rgba(255, 255, 255, 0.08)',
                    background: 'rgba(18, 18, 22, 0.86)',
                    backdropFilter: 'blur(16px)',
                    WebkitBackdropFilter: 'blur(16px)',
                    color: '#A1A1AA',
                    fontSize: 11.5,
                    pointerEvents: 'none',
                  }}
                >
                  <Loader2 size={12} strokeWidth={1.5} className="rs-spin" />
                  <span>切换对局中</span>
                </div>
              ) : store.error ? (
                <div
                  role="alert"
                  style={{
                    position: 'absolute',
                    top: 46,
                    left: '50%',
                    transform: 'translateX(-50%)',
                    zIndex: 8,
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: 8,
                    maxWidth: 'min(480px, calc(100% - 32px))',
                    height: 28,
                    padding: '0 10px',
                    borderRadius: 9999,
                    border: '1px solid rgba(239, 68, 68, 0.28)',
                    background: 'rgba(20, 16, 18, 0.92)',
                    backdropFilter: 'blur(16px)',
                    WebkitBackdropFilter: 'blur(16px)',
                    color: '#FAFAFA',
                    fontSize: 11.5,
                  }}
                >
                  <AlertCircle
                    size={12}
                    strokeWidth={1.5}
                    style={{ color: '#EF4444', flexShrink: 0 }}
                  />
                  <span
                    style={{
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                      whiteSpace: 'nowrap',
                      color: '#D4D4D8',
                    }}
                  >
                    {store.error}
                  </span>
                  <button
                    type="button"
                    className="btn-ghost"
                    onClick={() => {
                      void refreshAll();
                    }}
                    style={{ height: 20, padding: '0 5px', color: '#FAFAFA' }}
                  >
                    重试
                  </button>
                </div>
              ) : null}
            </div>
          )}

          <FinalCutTimeline
            detail={store.detail}
            currentSec={store.currentSec}
            isPlaying={store.isPlaying}
            playbackSpeed={store.playbackSpeed}
            selectedPivotRank={store.selectedPivotRank}
            tabHudOpen={store.tabHudOpen}
            directorFollow={store.directorFollow}
            auditing={store.auditing}
            auditError={store.auditError}
            onTogglePlay={store.togglePlay}
            onSeek={store.seekTo}
            onSpeedChange={store.setPlaybackSpeed}
            onJumpToPivot={store.jumpToPivot}
            onToggleTabHud={store.toggleTabHud}
            onToggleDirectorFollow={handleToggleDirectorFollow}
            onRunAudit={handleRunAudit}
            onDismissAuditError={store.dismissAuditError}
            onOpenSettings={handleOpenSettings}
          />
        </>
      )}

      {dragActive ? (
        <div
          aria-hidden="true"
          style={{
            position: 'fixed',
            inset: 12,
            zIndex: 110,
            borderRadius: 14,
            border: '1.5px dashed rgba(255, 255, 255, 0.34)',
            background: 'rgba(9, 9, 11, 0.78)',
            backdropFilter: 'blur(10px)',
            WebkitBackdropFilter: 'blur(10px)',
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            justifyContent: 'center',
            gap: 10,
            color: '#FAFAFA',
            pointerEvents: 'none',
          }}
        >
          <Upload size={26} strokeWidth={1.5} style={{ color: '#A1A1AA' }} />
          <span style={{ fontSize: 14, fontWeight: 560 }}>
            松开导入 .rofl 回放或对局 JSON
          </span>
        </div>
      ) : null}

      <TabScoreboardOverlay
        open={store.tabHudOpen}
        detail={store.detail}
        currentSec={store.currentSec}
        focusParticipantId={store.focusParticipantId}
        unspentGoldThreshold={store.preferences.unspentGoldAlert}
        onSelectParticipant={handleSelectParticipant}
        onScoutSummoner={(name) => {
          store.setTabHudOpen(false);
          openScout(name);
        }}
      />

      <SummonerScoutModal
        open={store.scoutOpen}
        initialQuery={store.scoutInitialQuery}
        lcuConnected={Boolean(store.status?.lcuConnected)}
        isStaticDemo={store.isStaticDemo}
        onClose={() => setScoutOpen(false)}
        onSearchSummoner={store.searchSummoner}
        onLoadScoutMatch={store.loadScoutMatch}
      />

      <CommandBrainModal
        open={store.cmdOpen}
        tab={store.cmdTab}
        onTabChange={store.setCmdTab}
        onClose={() => setCmdOpen(false)}
        onOpenSettings={handleOpenSettings}
        status={store.status}
        rules={store.rules}
        chatMessages={store.chatMessages}
        lastToolCalls={store.lastToolCalls}
        chatBusy={store.chatBusy}
        onSendChat={handleSendChat}
        onSeekTimestamp={handleSeekTimestamp}
        onSaveRule={store.saveRule}
        onDeleteRule={store.deleteRule}
        onDistillRules={store.distillRules}
      />

      <ByokSettingsModal
        open={store.settingsOpen}
        onClose={() => setSettingsOpen(false)}
        config={store.config}
        status={store.status}
        preferences={store.preferences}
        storageStats={store.storageStats}
        rules={store.rules}
        isStaticDemo={store.isStaticDemo}
        onSaveConfig={store.saveConfig}
        onClearApiKey={store.clearApiKey}
        onTestByok={store.testByok}
        onSavePreferences={store.savePreferences}
        onEnableReplayCfg={store.enableReplayCfg}
        onSyncMatches={handleRefreshMatches}
        onRefreshStorageStats={store.refreshStorageStats}
        onClearStorage={store.clearStorage}
        onImportRules={store.importRulesJson}
        onOpenShortcuts={handleOpenShortcuts}
        onShutdownEngine={handleShutdownEngine}
      />

      <ShortcutHelpModal
        open={store.shortcutsOpen}
        onClose={() => setShortcutsOpen(false)}
        onTriggerAction={handleShortcutAction}
      />
    </main>
  );
}
