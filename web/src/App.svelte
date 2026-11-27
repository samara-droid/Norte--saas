<script>
  import { onMount } from 'svelte';

  const navItems = [
    { id: 'home', label: 'Visão geral', icon: '◫' },
    { id: 'agenda', label: 'Minha agenda', icon: '▦' },
    { id: 'sessions', label: 'Registros', icon: '✎' },
    { id: 'performance', label: 'Meu desempenho', icon: '↗' },
    { id: 'twin', label: 'Gêmeo Digital', icon: '✧' },
    { id: 'assistant', label: 'Assistente IA', icon: '✳' }
  ];
  const weekdays = [
    { id: '1', label: 'Segunda-feira' }, { id: '2', label: 'Terça-feira' },
    { id: '3', label: 'Quarta-feira' }, { id: '4', label: 'Quinta-feira' },
    { id: '5', label: 'Sexta-feira' }, { id: '6', label: 'Sábado' }, { id: '7', label: 'Domingo' }
  ];
  const defaults = {
    profile: { name: '', goal: 'ENEM', target_date: '', weekly_hours: 10, availability: {} },
    subjects: [], blocks: [], sessions: [],
    metrics: { planned_minutes: 0, studied_minutes: 0, done_minutes: 0, done_blocks: 0, postponed_blocks: 0, pending_blocks: 0, cancelled_blocks: 0, sessions: 0, linked_sessions: 0, unlinked_sessions: 0, by_subject: {}, by_subject_planned: {}, by_subject_done: {} },
    twin: { period: '', history_weeks: 8, sessions: 0, blocks: 0, minimum_sessions: 6, minimum_weeks: 2, enough_data: false, missing_sessions: 0, insights: [] },
    report: { week: '', period: '', sufficient_data: false, sessions: 0, planned_minutes: 0, registered_minutes: 0, done_minutes: 0, linked_sessions: 0, unlinked_sessions: 0, block_states: {}, by_subject: [], suggestions: [], note: '' },
    insights: [], settings: { openrouter_configured: false, model: 'openai/gpt-4o-mini' }
  };

  let data = structuredClone(defaults);
  let theme = 'light';
  let view = 'home';
  let loading = true;
  let error = '';
  let notice = '';
  let week = mondayString(new Date());
  let showBlockForm = false;
  let showSessionForm = false;
  let editingBlock = null;
  let editingSession = null;
  let subjectName = '';
  let chatQuestion = '';
  let chatBusy = false;
  let chatMessages = [];
  let apiKey = '';
  let deleting = false;
  let simulationBlockId = '';
  let simulationDate = week;
  let simulationStart = '';
  let simulationResult = null;
  let simulationBusy = false;
  let authenticated = false;
  let username = '';
  let authMode = 'login';
  let authBusy = false;
  let authError = '';
  let authUsername = '';
  let authPassword = '';
  let authPasswordAgain = '';
  let planPreview = null;
  let planBusy = false;
  let planError = '';
  let blockForm = freshBlock();
  let sessionForm = freshSession();

  function localDate(date) {
    return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`;
  }
  function mondayString(date) {
    const d = new Date(date.getFullYear(), date.getMonth(), date.getDate());
    d.setDate(d.getDate() - ((d.getDay() + 6) % 7));
    return localDate(d);
  }
  function freshBlock() { return { date: week, start: '18:00', duration: 50, subject: data.subjects[0]?.name || '', content: '', status: 'planned' }; }
  function freshSession() {
    const now = new Date();
    return { block_id: 0, date: localDate(now), start: `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`, duration: 45, subject: data.subjects[0]?.name || '', content: '', activity: 'Leitura', focus: 0, difficulty: 0, notes: '' };
  }
  function sessionsForBlock(block) { return data.sessions.filter(session => session.block_id === block.id).length; }
  function dateFor(days) { const d = new Date(`${week}T12:00:00`); d.setDate(d.getDate() + days); return d; }
  function dateLabel(date, options = { weekday: 'long', day: 'numeric', month: 'short' }) { return new Intl.DateTimeFormat('pt-BR', options).format(date); }
  function minutes(value) { const hours = Math.floor((value || 0) / 60); const mins = (value || 0) % 60; return hours ? `${hours}h${mins ? ` ${mins}min` : ''}` : `${mins} min`; }
  function pct(a, b) { return b ? Math.min(100, Math.round((a / b) * 100)) : 0; }
  function subjectColor(name) { return data.subjects.find(s => s.name === name)?.color || '#7257d8'; }
  function statusLabel(status) { return ({ planned: 'Planejado', done: 'Concluído', postponed: 'Adiado', cancelled: 'Cancelado' })[status] || status; }
  function displayName() { return data.profile.name?.trim().split(/\s+/)[0] || 'estudante'; }
  function dateIsToday(value) { return value === localDate(new Date()); }
  function formatDate(value) { const d = new Date(`${value}T12:00:00`); return dateLabel(d, { day: 'numeric', month: 'short' }); }
  function timeGreeting() { const h = new Date().getHours(); return h < 12 ? 'Bom dia' : h < 18 ? 'Boa tarde' : 'Boa noite'; }
  $: weekEnd = dateFor(6);
  $: weekCaption = `${dateLabel(new Date(`${week}T12:00:00`), { day: 'numeric', month: 'long' })} — ${dateLabel(weekEnd, { day: 'numeric', month: 'long' })}`;
  $: todayBlocks = data.blocks.filter(b => b.date === localDate(new Date())).sort((a, b) => a.start.localeCompare(b.start));
  $: upcomingBlock = data.blocks.filter(b => b.status === 'planned' && b.date >= localDate(new Date())).sort((a, b) => `${a.date}${a.start}`.localeCompare(`${b.date}${b.start}`))[0];
  $: completion = pct(data.metrics.studied_minutes, data.metrics.planned_minutes);
  $: focusScores = data.sessions.map(session => session.focus).filter(score => score > 0);
  $: averageFocus = focusScores.length ? (focusScores.reduce((sum, score) => sum + score, 0) / focusScores.length).toFixed(1) : '—';
  $: focusFill = focusScores.length ? Number(averageFocus) * 20 : 0;
  $: totalBlocks = data.metrics.done_blocks + data.metrics.pending_blocks + data.metrics.postponed_blocks;
  $: blockCompletion = pct(data.metrics.done_blocks, totalBlocks);
  $: weekDays = Array.from({ length: 7 }, (_, i) => {
    const day = dateFor(i); const key = localDate(day);
    return { date: day, key, blocks: data.blocks.filter(b => b.date === key).sort((a, b) => a.start.localeCompare(b.start)), sessions: data.sessions.filter(s => s.date === key) };
  });
  $: recentSessions = [...data.sessions].sort((a, b) => `${b.date}${b.start}`.localeCompare(`${a.date}${a.start}`));
  $: subjectsSorted = [...data.subjects].sort((a, b) => (data.metrics.by_subject[b.name] || 0) - (data.metrics.by_subject[a.name] || 0));

  onMount(() => {
    theme = (localStorage.getItem('norte-theme') || localStorage.getItem('saas-theme')) === 'light' ? 'light' : 'dark';
    document.documentElement.dataset.theme = theme;
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', theme === 'dark' ? '#0b1020' : '#f7f6fb');
    checkAuth();
  });

  function toggleTheme() {
    theme = theme === 'dark' ? 'light' : 'dark';
    document.documentElement.dataset.theme = theme;
    localStorage.setItem('norte-theme', theme);
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', theme === 'dark' ? '#0b1020' : '#f7f6fb');
  }

  async function request(path, options = {}) {
    const response = await fetch(path, { ...options, headers: { 'Content-Type': 'application/json', ...(options.headers || {}) } });
    if (response.status === 204) return null;
    const body = await response.json().catch(() => ({}));
    if (!response.ok) {
      const failure = new Error(body.error || 'Não foi possível concluir. Tente novamente.');
      failure.status = response.status;
      throw failure;
    }
    return body;
  }
  async function refresh() {
    loading = true; error = '';
    try {
      data = await request(`/api/bootstrap?week=${week}`);
      const saved = data.profile.availability || {};
      data.profile.availability = Object.fromEntries(weekdays.map(day => [day.id, saved[day.id] || { enabled: Number(day.id) <= 5, start: '18:00', end: '21:00' }]));
    }
    catch (e) {
      if (e.status === 401) {
        authenticated = false;
        authError = 'Sua sessão expirou. Entre novamente para continuar.';
      } else error = e.message;
    }
    finally { loading = false; }
  }
  async function checkAuth() {
    try {
      const session = await request('/api/auth/session');
      authenticated = Boolean(session.authenticated);
      username = session.username || '';
      if (authenticated) await refresh();
      else loading = false;
    } catch (e) {
      loading = false;
      authError = e.message;
    }
  }
  async function submitAuth(event) {
    event.preventDefault();
    authError = '';
    if (authMode === 'register' && authPassword !== authPasswordAgain) {
      authError = 'As senhas não coincidem.';
      return;
    }
    authBusy = true;
    try {
      const endpoint = authMode === 'register' ? '/api/auth/register' : '/api/auth/login';
      const result = await request(endpoint, {
        method: 'POST',
        body: JSON.stringify({ username: authUsername, password: authPassword })
      });
      authenticated = true;
      username = result.username || authUsername;
      authPassword = '';
      authPasswordAgain = '';
      error = '';
      await refresh();
    } catch (e) {
      authError = e.message;
    } finally {
      authBusy = false;
    }
  }
  async function logout() {
    try { await request('/api/auth/logout', { method: 'POST', body: '{}' }); }
    catch (e) { toast(e.message, true); return; }
    authenticated = false;
    username = '';
    data = structuredClone(defaults);
    chatMessages = [];
    authMode = 'login';
    loading = false;
    authError = '';
  }
  async function saveProfile(event) {
    event?.preventDefault();
    try {
      await request('/api/profile', { method: 'PUT', body: JSON.stringify(data.profile) });
      toast('Preferências salvas.');
    } catch (e) { toast(e.message, true); }
  }
  function toast(text, isError = false) { notice = text; if (isError) error = text; setTimeout(() => { if (notice === text) notice = ''; }, 2800); }
  function changeWeek(direction) { const d = new Date(`${week}T12:00:00`); d.setDate(d.getDate() + direction * 7); week = localDate(d); planPreview = null; simulationResult = null; refresh(); }
  function openBlock(block = null) {
    editingBlock = block;
    blockForm = block ? { ...block } : { ...freshBlock(), date: week };
    showBlockForm = true;
  }
  async function saveBlock(event) {
    event.preventDefault();
    try {
      week = mondayString(new Date(`${blockForm.date}T12:00:00`));
      if (editingBlock) await request(`/api/blocks/${editingBlock.id}`, { method: 'PATCH', body: JSON.stringify(blockForm) });
      else await request('/api/blocks', { method: 'POST', body: JSON.stringify(blockForm) });
      showBlockForm = false; planPreview = null; await refresh(); toast(editingBlock ? 'Bloco atualizado.' : 'Bloco adicionado à agenda.');
    } catch (e) { toast(e.message, true); }
  }
  async function previewPlan() {
    planBusy = true; planError = ''; planPreview = null;
    try {
      planPreview = await request('/api/plan/preview', { method: 'POST', body: JSON.stringify({ week }) });
    } catch (e) { planError = e.message; toast(e.message, true); }
    finally { planBusy = false; }
  }
  function discardPreview() { planPreview = null; planError = ''; }
  async function applyPlan() {
    if (!planPreview) return;
    planBusy = true; planError = '';
    try {
      const result = await request('/api/plan/apply', { method: 'POST', body: JSON.stringify({ week, proposals: planPreview.proposals }) });
      planPreview = null; await refresh(); toast(result.message);
    } catch (e) { planError = e.message; toast(e.message, true); }
    finally { planBusy = false; }
  }
  function selectSimulationBlock() {
    const block = data.blocks.find(item => item.id === Number(simulationBlockId));
    simulationStart = block?.start || '';
    if (block) simulationDate = block.date;
    simulationResult = null;
  }
  async function simulateMove(event) {
    event.preventDefault();
    if (!simulationBlockId || !simulationDate) return;
    simulationBusy = true;
    try {
      simulationResult = await request('/api/plan/simulate', { method: 'POST', body: JSON.stringify({ block_id: Number(simulationBlockId), date: simulationDate, start: simulationStart }) });
    } catch (e) { toast(e.message, true); }
    finally { simulationBusy = false; }
  }
  async function setBlockStatus(block, status) {
    try { await request(`/api/blocks/${block.id}`, { method: 'PATCH', body: JSON.stringify({ ...block, status }) }); planPreview = null; await refresh(); }
    catch (e) { toast(e.message, true); }
  }
  async function removeBlock(block) {
    if (!confirm('Excluir este bloco da agenda?')) return;
    try { await request(`/api/blocks/${block.id}`, { method: 'DELETE' }); planPreview = null; await refresh(); toast('Bloco excluído.'); }
    catch (e) { toast(e.message, true); }
  }
  function openSession(session = null) {
    editingSession = session;
    sessionForm = session ? { ...session } : freshSession();
    showSessionForm = true;
  }
  function openSessionFromBlock(block) {
    editingSession = null;
    sessionForm = { block_id: block.id, date: block.date, start: block.start, duration: block.duration, subject: block.subject, content: block.content || '', activity: 'Leitura', focus: 0, difficulty: 0, notes: '' };
    showSessionForm = true;
  }
  async function saveSession(event) {
    event.preventDefault();
    try {
      week = mondayString(new Date(`${sessionForm.date}T12:00:00`));
      if (editingSession) await request(`/api/sessions/${editingSession.id}`, { method: 'PATCH', body: JSON.stringify(sessionForm) });
      else await request('/api/sessions', { method: 'POST', body: JSON.stringify(sessionForm) });
      showSessionForm = false; await refresh(); toast(editingSession ? 'Registro atualizado.' : 'Sessão registrada.');
    } catch (e) { toast(e.message, true); }
  }
  async function removeSession(session) {
    if (!confirm('Excluir este registro de estudo?')) return;
    try { await request(`/api/sessions/${session.id}`, { method: 'DELETE' }); await refresh(); toast('Registro excluído.'); }
    catch (e) { toast(e.message, true); }
  }
  async function addSubject(event) {
    event.preventDefault(); if (!subjectName.trim()) return;
    try { await request('/api/subjects', { method: 'POST', body: JSON.stringify({ name: subjectName, priority: 3 }) }); subjectName = ''; await refresh(); toast('Matéria adicionada.'); }
    catch (e) { toast(e.message, true); }
  }
  async function deleteSubject(subject) {
    if (!confirm(`Remover ${subject.name} das matérias? Os registros anteriores serão mantidos.`)) return;
    try { await request(`/api/subjects/${subject.id}`, { method: 'DELETE' }); await refresh(); }
    catch (e) { toast(e.message, true); }
  }
  async function updateSubjectPriority(subject, event) {
    const priority = Number(event.currentTarget.value);
    try { await request(`/api/subjects/${subject.id}`, { method: 'PATCH', body: JSON.stringify({ priority }) }); await refresh(); }
    catch (e) { toast(e.message, true); }
  }
  async function saveSettings(event) {
    event.preventDefault();
    try {
      await request('/api/settings', { method: 'PUT', body: JSON.stringify({ key: apiKey, model: data.settings.model }) });
      apiKey = ''; await refresh(); toast('Configurações de IA salvas.');
    } catch (e) { toast(e.message, true); }
  }
  async function sendQuestion(event) {
    event.preventDefault(); const question = chatQuestion.trim(); if (!question || chatBusy) return;
    chatMessages = [...chatMessages, { role: 'user', text: question }]; chatQuestion = ''; chatBusy = true;
    try { const result = await request('/api/ai/chat', { method: 'POST', body: JSON.stringify({ message: question, week }) }); chatMessages = [...chatMessages, { role: 'assistant', text: result.answer }]; }
    catch (e) { chatMessages = [...chatMessages, { role: 'error', text: e.message }]; }
    finally { chatBusy = false; }
  }
  async function wipeData() {
    if (!confirm('Apagar permanentemente seus registros, matérias e configurações deste app? Faça uma exportação antes se quiser guardar uma cópia.')) return;
    deleting = true;
    try { await request('/api/data', { method: 'DELETE' }); chatMessages = []; await refresh(); toast('Dados apagados.'); }
    catch (e) { toast(e.message, true); }
    finally { deleting = false; }
  }
</script>

<svelte:head>
  <title>{view === 'home' ? 'Visão geral' : (navItems.find(i => i.id === view)?.label || 'Configurações')} · Norte</title>
</svelte:head>

{#if !authenticated && !loading}
  <main class="auth-screen">
    <section class="auth-card">
      <a class="auth-brand" href="/" aria-label="Norte">
        <span class="compass-mark" aria-hidden="true"><svg viewBox="0 0 48 48"><circle cx="24" cy="24" r="20"/><path class="north-needle" d="M24 8 29 25 24 22 19 25Z"/><path d="M24 4v4M44 24h-4M24 44v-4M4 24h4"/></svg></span>
        <span><strong>Norte</strong><small>ROTINA DE ESTUDOS</small></span>
      </a>
      <div class="eyebrow">{authMode === 'login' ? 'SEU ESPAÇO DE ESTUDOS' : 'CADASTRO ABERTO'}</div>
      <h1>{authMode === 'login' ? 'Que bom ter você de volta.' : 'Crie sua conta Norte.'}</h1>
      <p class="auth-description">{authMode === 'login' ? 'Entre para acessar seu planejamento e seus registros.' : 'Comece seu espaço pessoal enquanto houver vagas disponíveis.'}</p>
      <form class="auth-form" onsubmit={submitAuth}>
        <label class="field"><span>Nome de usuário</span><input bind:value={authUsername} autocomplete="username" required minlength="3" maxlength="32" placeholder="seu.usuario" /></label>
        <label class="field"><span>Senha</span><input type="password" bind:value={authPassword} autocomplete={authMode === 'login' ? 'current-password' : 'new-password'} required minlength="12" maxlength="256" placeholder="Pelo menos 12 caracteres" /></label>
        {#if authMode === 'register'}
          <label class="field"><span>Repita a senha</span><input type="password" bind:value={authPasswordAgain} autocomplete="new-password" required minlength="12" maxlength="256" placeholder="Digite a senha novamente" /></label>
        {/if}
        {#if authError}<p class="auth-error" role="alert">{authError}</p>{/if}
        <button class="button button-primary auth-submit" type="submit" disabled={authBusy}>{authBusy ? 'Aguarde…' : authMode === 'login' ? 'Entrar' : 'Criar conta'}</button>
      </form>
      <p class="auth-switch">{authMode === 'login' ? 'Ainda não tem uma conta?' : 'Já tem uma conta?'} <button type="button" onclick={() => { authMode = authMode === 'login' ? 'register' : 'login'; authError = ''; }}>{authMode === 'login' ? 'Criar conta' : 'Fazer login'}</button></p>
      <div class="auth-footnote">Seus dados de estudo ficam separados por conta.</div>
    </section>
  </main>
{:else}
<div class="app-shell">
  <aside class="sidebar">
    <a class="brand" href="#home" onclick={() => view = 'home'} aria-label="Norte início">
      <span class="compass-mark" aria-hidden="true"><svg viewBox="0 0 48 48"><circle cx="24" cy="24" r="20"/><path class="north-needle" d="M24 8 29 25 24 22 19 25Z"/><path d="M24 4v4M44 24h-4M24 44v-4M4 24h4"/></svg></span><span class="brand-name">Norte<span>rotina de estudos</span></span>
    </a>
    <div class="side-label">ESPAÇO DE ESTUDO</div>
    <nav class="main-nav" aria-label="Navegação principal">
      {#each navItems as item}
        <button class:active={view === item.id} class="nav-item" onclick={() => view = item.id}>
          <span class="nav-icon">{item.icon}</span><span>{item.label}</span>
          {#if item.id === 'twin'}<span class="nav-pill twin-pill">Diferencial</span>{/if}
          {#if item.id === 'assistant'}<span class="nav-pill">IA</span>{/if}
        </button>
      {/each}
    </nav>
    <div class="sidebar-bottom">
      <div class="sidebar-tip"><div class="tip-stars">✳</div><p>Pequenos passos também contam.</p><span>Uma rotina possível vale mais que um plano perfeito.</span></div>
      <button class:active={view === 'settings'} class="nav-item settings-link" onclick={() => view = 'settings'}><span class="nav-icon">⚙</span><span>Configurações</span></button>
      <div class="local-status"><span></span> Dados separados por conta</div>
    </div>
  </aside>

  <main class="main-area">
    <header class="topbar">
      <div class="breadcrumb"><span>Seu espaço</span><b>/</b><strong>{navItems.find(i => i.id === view)?.label || 'Configurações'}</strong></div>
      <div class="topbar-right">
        <button class="week-control" onclick={() => changeWeek(-1)} aria-label="Semana anterior">‹</button>
        <span class="week-top-label">{weekCaption}</span>
        <button class="week-control" onclick={() => changeWeek(1)} aria-label="Próxima semana">›</button>
        <button class="theme-toggle" onclick={toggleTheme} aria-label={theme === 'dark' ? 'Ativar modo claro' : 'Ativar modo escuro'} title={theme === 'dark' ? 'Modo claro' : 'Modo escuro'}>{theme === 'dark' ? '☼' : '☾'}</button>
        <button class="avatar" onclick={() => view = 'settings'} aria-label={`Conta ${username}; abrir configurações`}>{displayName().slice(0, 1).toUpperCase()}</button>
        <button class="logout-button" onclick={logout} aria-label="Sair da conta">Sair</button>
      </div>
    </header>

    {#if loading}
      <div class="loading-state"><div class="loader"></div><span>Preparando seu espaço de estudo…</span></div>
    {:else if error && !data.subjects.length}
      <div class="error-state"><div class="error-mark">!</div><h2>Não foi possível carregar seus dados</h2><p>{error}</p><button class="button button-primary" onclick={refresh}>Tentar novamente</button></div>
    {:else}
      <div class="page-content">
        {#if view === 'home'}
          <section class="welcome-row">
            <div><div class="eyebrow">{dateLabel(new Date(), { weekday: 'long', day: 'numeric', month: 'long' })}</div><h1>{timeGreeting()}, {displayName()} <span class="wave">✦</span></h1><p class="subheading">Um passo de cada vez. Veja como está sua semana de estudos.</p></div>
            <div class="quick-actions"><button class="button button-soft" onclick={() => openBlock()}>＋ Planejar estudo</button><button class="button button-primary" onclick={() => openSession()}>＋ Registrar sessão</button></div>
          </section>

          <section class="stats-grid" aria-label="Resumo da semana">
            <article class="stat-card stat-lilac"><div class="stat-top"><span class="stat-icon">◷</span><span class="stat-caption">SESSÕES & FOCO</span></div><div class="stat-value">{minutes(data.metrics.studied_minutes)}</div><div class="stat-foot">{data.metrics.sessions} sessões <span class="stat-dot">·</span> foco autoavaliado {averageFocus}/5</div><div class="stat-ring focus-ring" style={`--fill:${focusFill}%`}><span>{averageFocus}</span><small>/5</small></div></article>
            <article class="stat-card"><div class="stat-top"><span class="stat-icon peach">▤</span><span class="stat-caption">PLANEJADO</span></div><div class="stat-value">{minutes(data.metrics.planned_minutes)}</div><div class="stat-foot">{minutes(data.metrics.studied_minutes)} registrados nesta semana</div><div class="stat-ring plan-ring" style={`--fill:${completion}%`}><span>{completion}%</span></div></article>
            <article class="stat-card"><div class="stat-top"><span class="stat-icon mint">✓</span><span class="stat-caption">RITMO DOS BLOCOS</span></div><div class="stat-value">{data.metrics.done_blocks}<small> / {totalBlocks}</small></div><div class="stat-foot">blocos concluídos <span class="stat-dot">·</span> {data.metrics.postponed_blocks} adiados</div><div class="stat-ring done-ring" style={`--fill:${blockCompletion}%`}><span>{blockCompletion}%</span></div></article>
          </section>

          <section class="home-columns">
            <article class="panel today-panel">
              <div class="panel-heading"><div><div class="eyebrow">SEU DIA</div><h2>Agenda de hoje</h2></div><button class="text-button" onclick={() => view = 'agenda'}>Ver semana <span>→</span></button></div>
              {#if todayBlocks.length}
                <div class="today-list">{#each todayBlocks as block}<div class="today-item"><div class="time-rail"><span>{block.start}</span><i></i></div><div class="today-card" style={`--subject:${subjectColor(block.subject)}`}><div class="today-title"><strong>{block.subject}</strong><span class={`status status-${block.status}`}>{statusLabel(block.status)}</span></div><p>{block.content || 'Sessão de estudo'}</p><div class="today-meta">{minutes(block.duration)} <span>·</span> {block.status === 'planned' ? 'Bloco planejado' : statusLabel(block.status)}</div>{#if block.status === 'planned'}<button class="mini-complete" onclick={() => setBlockStatus(block, 'done')}>Marcar como concluído</button>{/if}</div></div>{/each}</div>
              {:else}
                <div class="empty-inline"><span class="empty-illustration">☀</span><div><strong>Sem blocos para hoje</strong><p>Seu dia também pode ter espaço para respirar.</p></div><button class="small-outline" onclick={() => openBlock()}>Planejar um bloco</button></div>
              {/if}
              <div class="panel-footer"><span class="footer-check">✓</span> Planeje com flexibilidade. Você pode ajustar seus blocos a qualquer momento.</div>
            </article>

            <article class="panel week-panel twin-dashboard">
              <div class="panel-heading"><div><div class="eyebrow">PADRÕES & SIMULAÇÃO</div><h2>Seu Gêmeo Digital</h2></div><button class="text-button" onclick={() => view = 'twin'}>Explorar <span>→</span></button></div>
              <div class="twin-dashboard-body">
                <div class="twin-network" aria-hidden="true">
                  <svg viewBox="0 0 260 220" role="presentation">
                    <defs><radialGradient id="nodeGlow"><stop stop-color="#d7fbff"/><stop offset="1" stop-color="#9f7cff"/></radialGradient><linearGradient id="lineGlow"><stop stop-color="#59d8ef" stop-opacity=".55"/><stop offset=".55" stop-color="#7e83ef" stop-opacity=".8"/><stop offset="1" stop-color="#ca78ff" stop-opacity=".6"/></linearGradient><filter id="softGlow"><feGaussianBlur stdDeviation="3.5" result="blur"/><feMerge><feMergeNode in="blur"/><feMergeNode in="SourceGraphic"/></feMerge></filter></defs>
                    <g class="network-lines"><path d="M43 111 77 57 124 38 167 58 209 92 194 144 149 177 99 164 57 145 43 111 124 38 149 177 77 57 194 144 57 145 167 58 99 164 209 92 43 111 167 58 149 177 77 57 209 92 99 164 194 144 57 145 124 38"/><path d="m77 57 47 73 43-72M43 111l81 19 85-38m-152 53 67-34 45 66"/></g>
                    <g class="network-nodes" filter="url(#softGlow)"><circle cx="43" cy="111" r="4"/><circle cx="77" cy="57" r="4"/><circle cx="124" cy="38" r="4.5"/><circle cx="167" cy="58" r="4"/><circle cx="209" cy="92" r="4"/><circle cx="194" cy="144" r="4.5"/><circle cx="149" cy="177" r="4"/><circle cx="99" cy="164" r="4.5"/><circle cx="57" cy="145" r="3.5"/><circle cx="124" cy="130" r="5"/><circle cx="77" cy="104" r="3"/><circle cx="169" cy="112" r="3.5"/><circle cx="108" cy="84" r="3"/></g>
                  </svg>
                </div>
                <div class="twin-highlight"><span class="eyebrow">{data.insights[0]?.kind === 'fact' ? 'OBSERVAÇÃO DOS REGISTROS' : 'SEU PRÓXIMO PASSO'}</span><strong>{data.insights[0]?.title || 'Sua rotina está começando'}</strong><p>{data.insights[0]?.text || 'Registre sessões para começar a visualizar padrões da sua semana.'}</p><div class="twin-data-foot"><span class="signal-dot"></span>{data.twin.sessions} sessões no período de {data.twin.history_weeks} semanas</div><button class="button button-ghost twin-action" onclick={() => view = 'twin'}>Ver padrões e simular mudança <span>→</span></button></div>
              </div>
            </article>
          </section>

          <section class="insight-strip"><div class="insight-icon">✧</div><div class="insight-copy"><span class="eyebrow">UM OLHAR SOBRE SUA ROTINA</span><strong>{data.insights[0]?.title || 'Seu ritmo está começando'}</strong><p>{data.insights[0]?.text || 'Registre algumas sessões para visualizar padrões baseados nos seus próprios dados.'}</p></div><button class="text-button" onclick={() => view = 'twin'}>Explorar meu Gêmeo Digital <span>→</span></button></section>

        {:else if view === 'agenda'}
          <section class="page-title-row"><div><div class="eyebrow">ORGANIZAÇÃO FLEXÍVEL</div><h1>Minha agenda</h1><p class="subheading">Planeje blocos possíveis. Ajuste quando a vida acontecer.</p></div><div class="quick-actions"><button class="button button-soft" onclick={previewPlan} disabled={planBusy}>{planBusy ? 'Gerando prévia…' : '✧ Montar semana'}</button><button class="button button-primary" onclick={() => openBlock()}>＋ Novo bloco</button></div></section>
          <div class="week-toolbar"><button class="week-control large" onclick={() => changeWeek(-1)}>‹</button><div><strong>{weekCaption}</strong><span>Semana de estudos</span></div><button class="week-control large" onclick={() => changeWeek(1)}>›</button><button class="button button-ghost today-button" onclick={() => { week = mondayString(new Date()); planPreview = null; refresh(); }}>Ir para esta semana</button></div>
          {#if planPreview}
            <section class="panel plan-preview" aria-labelledby="plan-preview-title">
              <div class="panel-heading"><div><div class="eyebrow">PRÉVIA SEM GRAVAR · {planPreview.period}</div><h2 id="plan-preview-title">Revise antes de aplicar</h2></div><span class="report-badge">Nada foi salvo</span></div>
              <p class="plan-message">{planPreview.message}</p>
              <div class="plan-metrics">
                <div><span>Meta semanal</span><strong>{minutes(planPreview.target_minutes)}</strong></div>
                <div><span>Já planejado</span><strong>{minutes(planPreview.existing_minutes)}</strong></div>
                <div><span>Novos blocos</span><strong>{minutes(planPreview.proposed_minutes)}</strong></div>
                <div><span>Ainda falta</span><strong>{minutes(planPreview.shortfall_minutes)}</strong></div>
              </div>
              {#if planPreview.warnings?.length}<ul class="plan-warnings">{#each planPreview.warnings as warning}<li>{warning}</li>{/each}</ul>{/if}
              {#if planPreview.proposals.length}
                <div class="plan-proposals">{#each planPreview.proposals as proposal, index}
                  <article class={`plan-proposal plan-${proposal.kind}`}>
                    <div class="plan-proposal-head"><span class={`status ${proposal.kind === 'move' ? 'status-postponed' : 'status-planned'}`}>{proposal.kind === 'move' ? 'Remarcar bloco adiado' : 'Novo bloco'}</span><span>{proposal.reason}</span></div>
                    {#if proposal.kind === 'move'}<p class="plan-from">Hoje em {formatDate(proposal.from_date)} às {proposal.from_start}</p>{/if}
                    <div class="plan-fields">
                      <label class="field"><span>Matéria</span><select bind:value={proposal.subject}>{#if !data.subjects.some(subject => subject.name === proposal.subject)}<option value={proposal.subject}>{proposal.subject} (fora das matérias atuais)</option>{/if}{#each data.subjects as subject}<option value={subject.name}>{subject.name}</option>{/each}</select></label>
                      <label class="field"><span>Data</span><input type="date" bind:value={proposal.date} /></label>
                      <label class="field"><span>Início</span><input type="time" bind:value={proposal.start} /></label>
                      <label class="field"><span>Duração (min)</span><input type="number" min="5" max="720" step="5" bind:value={proposal.duration} /></label>
                      <button type="button" class="plan-remove" onclick={() => planPreview.proposals.splice(index, 1)} aria-label="Remover esta proposta da prévia">×</button>
                    </div>
                  </article>
                {/each}</div>
              {/if}
              {#if planError}<p class="plan-error" role="alert">{planError}</p>{/if}
              <div class="modal-actions">
                <button class="button button-ghost" onclick={discardPreview} disabled={planBusy}>Descartar prévia</button>
                <button class="button button-primary" onclick={applyPlan} disabled={planBusy || !planPreview.proposals.length}>{planBusy ? 'Aplicando…' : 'Aceitar e salvar'}</button>
              </div>
            </section>
          {:else if planError}
            <p class="plan-error" role="alert">{planError}</p>
          {/if}
          <div class="agenda-week">{#each weekDays as day}<article class:agenda-today={dateIsToday(day.key)} class="day-card"><div class="day-heading"><div class="day-number">{dateLabel(day.date,{day:'2-digit'})}</div><div><strong>{dateLabel(day.date,{weekday:'long'})}</strong><span>{day.blocks.length} {day.blocks.length === 1 ? 'bloco' : 'blocos'} · {day.sessions.length} sessões registradas</span></div><button class="add-day" onclick={() => { blockForm = { ...freshBlock(), date: day.key }; editingBlock = null; showBlockForm = true; }} aria-label="Adicionar bloco">＋</button></div>
            {#if day.blocks.length}<div class="day-block-list">{#each day.blocks as block}<div class="agenda-block" style={`--subject:${subjectColor(block.subject)}`}><div class="agenda-time">{block.start}<span>{minutes(block.duration)}</span></div><div class="agenda-block-content"><strong>{block.subject}</strong><span>{block.content || 'Sessão de estudo'}{sessionsForBlock(block) ? ` · ${sessionsForBlock(block)} registro(s) vinculado(s)` : ''}</span></div><span class={`status status-${block.status}`}>{statusLabel(block.status)}</span><div class="block-actions"><button title="Editar bloco" onclick={() => openBlock(block)}>✎</button>{#if block.status !== 'cancelled'}<button title="Registrar sessão deste bloco" onclick={() => openSessionFromBlock(block)}>↳</button>{/if}{#if block.status === 'planned'}<button title="Marcar concluído" onclick={() => setBlockStatus(block,'done')}>✓</button><button title="Adiar" onclick={() => setBlockStatus(block,'postponed')}>↷</button>{:else if block.status === 'postponed'}<button title="Voltar para planejado" onclick={() => setBlockStatus(block,'planned')}>↶</button>{/if}<button title="Excluir bloco" onclick={() => removeBlock(block)}>×</button></div></div>{/each}</div>
            {:else}<div class="day-empty">Um dia sem blocos também faz parte de uma rotina equilibrada.</div>{/if}
          </article>{/each}</div>
          <div class="gentle-note"><span>✧</span> Blocos adiados não são falhas. Reorganize só o que ainda faz sentido para você.</div>

        {:else if view === 'sessions'}
          <section class="page-title-row"><div><div class="eyebrow">O QUE VOCÊ FEZ DE VERDADE</div><h1>Registros de estudo</h1><p class="subheading">Seus registros alimentam os resumos e padrões da rotina.</p></div><button class="button button-primary" onclick={() => openSession()}>＋ Registrar sessão</button></section>
          <section class="panel records-panel"><div class="panel-heading"><div><div class="eyebrow">{weekCaption}</div><h2>Sessões desta semana</h2></div><span class="records-count">{data.sessions.length} registros</span></div>
            {#if recentSessions.length}<div class="records-list">{#each recentSessions as session}<article class="record-row"><div class="record-date"><strong>{dateLabel(new Date(`${session.date}T12:00:00`),{day:'2-digit'})}</strong><span>{dateLabel(new Date(`${session.date}T12:00:00`),{month:'short'})}</span></div><div class="record-color" style={`--subject:${subjectColor(session.subject)}`}></div><div class="record-main"><strong>{session.subject}</strong><span>{session.content || session.activity}</span><small>{formatDate(session.date)}{session.start ? ` · ${session.start}` : ''} · {session.activity} · {session.block_id ? 'vinculado a bloco' : 'registro avulso'}</small></div><div class="record-duration">{minutes(session.duration)}</div><div class="record-actions"><button title="Editar registro" onclick={() => openSession(session)}>Editar</button><button title="Excluir registro" onclick={() => removeSession(session)}>×</button></div></article>{/each}</div>
            {:else}<div class="empty-state"><div class="empty-orbit">✎</div><h3>Seu primeiro registro começa por aqui</h3><p>Não precisa ser perfeito: anote a matéria, o tempo e o que estudou.</p><button class="button button-primary" onclick={() => openSession()}>Registrar estudo</button></div>{/if}
          </section>
          <div class="gentle-note"><span>♡</span> Registrar uma sessão mostra sua rotina — não é uma medida do quanto você aprendeu.</div>

        {:else if view === 'performance'}
          <section class="page-title-row"><div><div class="eyebrow">DADOS PARA ENTENDER SEU RITMO</div><h1>Meu desempenho</h1><p class="subheading">Uma visão da organização, sem confundir horas estudadas com domínio.</p></div><div class="period-switch"><button class="week-control" onclick={() => changeWeek(-1)}>‹</button><span>{weekCaption}</span><button class="week-control" onclick={() => changeWeek(1)}>›</button></div></section>
          <section class="performance-grid"><article class="panel performance-focus"><div class="eyebrow">TEMPO DE ESTUDO REGISTRADO</div><div class="big-number">{minutes(data.metrics.studied_minutes)}</div><p>somando {data.metrics.sessions} {data.metrics.sessions === 1 ? 'sessão registrada' : 'sessões registradas'} nesta semana</p><div class="comparison-bars"><div class="comparison-row"><span>Planejado</span><div><i class="bar-plan" style={`width:${data.metrics.planned_minutes ? 100 : 0}%`}></i></div><b>{minutes(data.metrics.planned_minutes)}</b></div><div class="comparison-row"><span>Registrado</span><div><i class="bar-done" style={`width:${completion}%`}></i></div><b>{minutes(data.metrics.studied_minutes)}</b></div></div><div class="caveat">A comparação usa o tempo planejado e o tempo registrado no período selecionado. Blocos concluídos somam {minutes(data.metrics.done_minutes)} e ficam contados à parte, sem entrar novamente no tempo registrado. Isso não representa aprendizagem.</div></article>
            <article class="panel performance-subjects"><div class="panel-heading"><div><div class="eyebrow">DISTRIBUIÇÃO</div><h2>Por matéria</h2></div></div>{#if data.subjects.length}<div class="subject-bars">{#each subjectsSorted as subject}<div class="subject-bar-row"><div class="subject-bar-title"><span><i style={`--subject:${subject.color}`}></i>{subject.name}</span><b>{minutes(data.metrics.by_subject[subject.name] || 0)} registrados</b></div><div class="subject-bar-track"><i style={`--subject:${subject.color};width:${pct(data.metrics.by_subject[subject.name]||0, data.metrics.studied_minutes)}%`}></i></div><small class="subject-mini">Planejado {minutes(data.metrics.by_subject_planned?.[subject.name] || 0)} · concluído {minutes(data.metrics.by_subject_done?.[subject.name] || 0)}</small></div>{/each}</div>{:else}<p class="muted">Adicione matérias em Configurações.</p>{/if}</article></section>
          <section class="panel weekly-summary"><div class="panel-heading"><div><div class="eyebrow">RELATÓRIO LOCAL · {data.report.period}</div><h2>Resumo da semana</h2></div><span class="report-badge">Recalculado dos registros</span></div>
            <div class="summary-cards"><div><span>Tempo planejado</span><strong>{minutes(data.report.planned_minutes)}</strong></div><div><span>Tempo registrado</span><strong>{minutes(data.report.registered_minutes)}</strong></div><div><span>Blocos concluídos</span><strong>{data.report.block_states?.done || 0} · {minutes(data.report.done_minutes)}</strong></div><div><span>Sessões registradas</span><strong>{data.report.sessions}</strong><small>{data.report.linked_sessions} vinculadas · {data.report.unlinked_sessions} avulsas</small></div></div>
            <p class="report-note">{data.report.note}</p>
            <p class="report-blocks">Estados dos blocos: {data.report.block_states?.planned || 0} planejados · {data.report.block_states?.done || 0} concluídos · {data.report.block_states?.postponed || 0} adiados · {data.report.block_states?.cancelled || 0} cancelados</p>
            {#if data.report.by_subject?.length}<div class="report-subjects"><div class="report-subject-head"><span>Matéria</span><span>Planejado</span><span>Registrado</span><span>Concluído</span></div>{#each data.report.by_subject as item}<div class="report-subject-row"><span><i style={`--subject:${item.color}`}></i>{item.name}</span><b>{minutes(item.planned_minutes)}</b><b>{minutes(item.registered_minutes)}</b><b>{minutes(item.done_minutes)}</b></div>{/each}</div>{/if}
            {#if data.report.suggestions?.length}<div class="report-suggestions"><span class="eyebrow">SUGESTÕES OPCIONAIS, JUSTIFICADAS PELOS DADOS</span>{#each data.report.suggestions as suggestion}<p>✧ {suggestion}</p>{/each}</div>{:else}<p class="muted">Sem dados suficientes para uma sugestão nesta semana.</p>{/if}
          </section>

        {:else if view === 'twin'}
          <section class="page-title-row"><div><div class="eyebrow">PADRÕES BASEADOS NOS SEUS REGISTROS</div><h1>Seu Gêmeo Digital <span class="sparkle">✧</span></h1><p class="subheading">Um espelho da sua organização — não uma avaliação da sua aprendizagem.</p></div></section>
          <section class="twin-intro"><div class="twin-orb">✳</div><div><span class="eyebrow">COMO FUNCIONA</span><h2>Seu ritmo, explicado com cuidado.</h2><p>O Gêmeo Digital compara o que foi planejado com o que você registrou nas últimas {data.twin.history_weeks} semanas até a semana selecionada. Cada observação inclui o período e os valores que a sustentam.</p></div></section>
          <section class="twin-sample"><span class="signal-dot"></span><span>{data.twin.sessions} sessões · {data.twin.period}</span><strong class:enough={data.twin.enough_data}>{data.twin.enough_data ? 'Amostra mínima atingida' : `Amostra inicial: faltam ${data.twin.missing_sessions} sessões`}</strong></section>
          <section class="insight-grid">{#each data.twin.insights as insight}<article class={`insight-card insight-${insight.kind}`}><div class="insight-card-icon">{insight.kind === 'fact' ? '◷' : insight.kind === 'suggestion' ? '✧' : '·'}</div><div class="eyebrow">{insight.kind === 'fact' ? 'DADO REGISTRADO' : insight.kind === 'suggestion' ? 'IDEIA OPCIONAL' : 'AMOSTRA INICIAL'}</div><h3>{insight.title}</h3><p>{insight.text}</p><div class="insight-evidence"><strong>Como foi calculado</strong><span>{insight.evidence}</span><small>{insight.period}</small></div></article>{/each}
            <article class="insight-card simulation-card"><div class="insight-card-icon">↗</div><div class="eyebrow">CENÁRIO, SEM SALVAR</div><h3>E se eu mover um bloco?</h3>
              {#if data.blocks.filter(block => block.status !== 'cancelled').length}<form class="simulation-form" onsubmit={simulateMove}><label class="field"><span>Bloco a testar</span><select bind:value={simulationBlockId} onchange={selectSimulationBlock} required><option value="">Escolha um bloco</option>{#each data.blocks.filter(block => block.status !== 'cancelled') as block}<option value={block.id}>{formatDate(block.date)} · {block.start} · {block.subject}</option>{/each}</select></label><label class="field"><span>Nova data</span><input type="date" bind:value={simulationDate} required /></label><label class="field"><span>Novo horário</span><input type="time" bind:value={simulationStart} required /></label><button class="button button-soft" type="submit" disabled={simulationBusy}>{simulationBusy ? 'Simulando…' : 'Simular mudança'}</button></form>
                {#if simulationResult}<div class="simulation-result" class:simulation-conflict={simulationResult.conflict || !simulationResult.within_availability}><strong>{simulationResult.conflict ? 'Há um conflito nesse horário' : simulationResult.within_availability ? 'Cenário possível' : 'Fora da disponibilidade'}</strong><p>{simulationResult.message}</p><div class="simulation-compare"><div><span>Dia atual</span><strong>{simulationResult.current.blocks} blocos · {minutes(simulationResult.current.minutes)}</strong></div><div><span>Dia proposto</span><strong>{simulationResult.proposed.blocks} blocos · {minutes(simulationResult.proposed.minutes)}</strong></div></div>{#if simulationResult.availability_window}<small>Disponibilidade do dia: {simulationResult.availability_window}</small>{/if}{#each simulationResult.warnings as warning}<p class="simulation-warning">• {warning}</p>{/each}<button type="button" class="text-button" onclick={() => { view = 'agenda'; openBlock(simulationResult.block); blockForm.date = simulationResult.to_date; blockForm.start = simulationResult.to_start; }}>Revisar este bloco na agenda →</button></div>{/if}
              {:else}<p>Adicione um bloco à agenda para testar como uma mudança de dia afetaria a organização da semana.</p><button class="text-button" onclick={() => view = 'agenda'}>Abrir agenda <span>→</span></button>{/if}</article>
          </section>
          <section class="data-note"><strong>O que estes dados não dizem</strong><p>Horários com mais registros não significam que você aprende melhor nesse período. Os indicadores descrevem organização e consistência, não domínio do conteúdo ou chance de aprovação.</p></section>

        {:else if view === 'assistant'}
          <section class="page-title-row"><div><div class="eyebrow">CONVERSA SOBRE A SUA ROTINA</div><h1>Assistente de estudos <span class="ai-badge">IA</span></h1><p class="subheading">Pergunte sobre registros e planejamento. Sugestões são sempre opcionais.</p></div></section>
          <section class="assistant-layout"><div class="assistant-chat panel"><div class="chat-head"><div class="chat-avatar">✳</div><div><strong>Seu assistente de rotina</strong><span><i class:connected={data.settings.openrouter_configured}></i>{data.settings.openrouter_configured ? 'OpenRouter conectado' : 'Configure a chave OpenRouter'}</span></div><button class="text-button" onclick={() => view = 'settings'}>Configurar</button></div>
              <div class="chat-messages">{#if !chatMessages.length}<div class="chat-welcome"><div class="chat-welcome-orb">✧</div><h2>Oi, {displayName()}!<br />Como posso ajudar?</h2><p>Posso ajudar a olhar seus registros e pensar em pequenos ajustes para a rotina.</p><div class="suggested-questions"><button onclick={() => chatQuestion = 'Como foi minha semana de estudos?'}>Como foi minha semana?</button><button onclick={() => chatQuestion = 'Que matérias receberam menos tempo nos meus registros?'}>Como distribuí meu tempo?</button><button onclick={() => chatQuestion = 'Há algum ajuste pequeno que eu poderia testar na próxima semana?'}>O que posso ajustar?</button></div></div>{:else}{#each chatMessages as message}<div class:mine={message.role === 'user'} class:reply-error={message.role === 'error'} class="chat-message"><div class="message-mark">{message.role === 'user' ? 'Você' : '✳'}</div><div class="message-text">{message.text}</div></div>{/each}{#if chatBusy}<div class="chat-message"><div class="message-mark">✳</div><div class="typing"><i></i><i></i><i></i></div></div>{/if}{/if}</div>
              <form class="chat-compose" onsubmit={sendQuestion}><textarea bind:value={chatQuestion} rows="2" placeholder="Pergunte sobre sua rotina..." aria-label="Sua pergunta" onkeydown={(e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); sendQuestion(e); } }}></textarea><button class="send-button" disabled={!chatQuestion.trim() || chatBusy} aria-label="Enviar pergunta">↑</button><small>Sua pergunta e um resumo do período selecionado serão enviados ao OpenRouter.</small></form>
            </div><aside class="assistant-aside"><div class="aside-card"><span class="aside-icon">⌁</span><strong>Período selecionado</strong><p>{weekCaption} · {data.metrics.sessions} sessões · {minutes(data.metrics.studied_minutes)} registrados · {data.metrics.pending_blocks} blocos pendentes</p></div><div class="aside-card privacy-card"><span class="aside-icon">◇</span><strong>Você no controle</strong><p>O assistente recebe apenas o resumo necessário do período selecionado. Sua chave fica guardada no espaço da sua conta e nenhuma mudança de agenda é aplicada automaticamente.</p></div><div class="aside-disclaimer">A IA pode cometer erros. Confira as informações e aceite apenas sugestões que façam sentido para você.</div></aside></section>

        {:else if view === 'settings'}
          <section class="page-title-row"><div><div class="eyebrow">DO SEU JEITO</div><h1>Configurações</h1><p class="subheading">Seu espaço é separado por conta. Você pode exportar ou apagar seus dados.</p></div></section>
          <div class="settings-layout"><div class="settings-main">
            <form class="panel settings-panel" onsubmit={saveProfile}><div class="settings-heading"><div class="settings-icon">◎</div><div><h2>Seu perfil de estudos</h2><p>Conte o que ajuda a organizar seu plano.</p></div></div><div class="form-grid"><label class="field"><span>Como gostaria de ser chamado?</span><input bind:value={data.profile.name} maxlength="80" placeholder="Seu nome" /></label><label class="field"><span>Objetivo principal</span><select bind:value={data.profile.goal}><option>ENEM</option><option>Vestibular</option><option>ENEM e vestibular</option><option>Outro</option></select></label><label class="field"><span>Data-alvo <em>opcional</em></span><input type="date" bind:value={data.profile.target_date} /></label><label class="field"><span>Horas de estudo por semana</span><input type="number" min="0" max="168" bind:value={data.profile.weekly_hours} /></label></div><div class="availability-editor"><div class="availability-title"><strong>Quando você costuma ter tempo?</strong><span>O montador de semana usa estes horários como sugestão.</span></div>{#each weekdays as day}<div class="availability-row"><label class="availability-day"><input type="checkbox" bind:checked={data.profile.availability[day.id].enabled} /><span>{day.label}</span></label><input type="time" aria-label={`${day.label}, início`} bind:value={data.profile.availability[day.id].start} disabled={!data.profile.availability[day.id].enabled} /><span class="availability-dash">até</span><input type="time" aria-label={`${day.label}, fim`} bind:value={data.profile.availability[day.id].end} disabled={!data.profile.availability[day.id].enabled} /></div>{/each}</div><div class="form-footer"><span>Você pode alterar isso quando quiser.</span><button class="button button-primary" type="submit">Salvar perfil</button></div></form>
            <section class="panel settings-panel"><div class="settings-heading"><div class="settings-icon peach-bg">▤</div><div><h2>Minhas matérias</h2><p>Escolha as matérias que aparecem no seu planejamento.</p></div></div><div class="subject-settings">{#each data.subjects as subject}<div class="subject-setting"><span class="subject-dot" style={`--subject:${subject.color}`}></span><strong>{subject.name}</strong><label class="priority-label">Prioridade <select aria-label={`Prioridade de ${subject.name}`} value={subject.priority} onchange={(event) => updateSubjectPriority(subject, event)}>{#each [1,2,3,4,5] as priority}<option value={priority}>{priority}</option>{/each}</select></label><button onclick={() => deleteSubject(subject)} aria-label={`Remover ${subject.name}`}>×</button></div>{/each}</div><form class="add-subject" onsubmit={addSubject}><input bind:value={subjectName} placeholder="Adicionar matéria" aria-label="Nome da matéria" maxlength="80" /><button class="button button-soft" type="submit">＋ Adicionar</button></form></section>
            <form class="panel settings-panel" onsubmit={saveSettings}><div class="settings-heading"><div class="settings-icon mint-bg">✳</div><div><h2>Assistente de IA</h2><p>O Norte usa somente a OpenRouter. A IA é opcional.</p></div></div><label class="field full-field"><span>Chave da API OpenRouter</span><input type="password" bind:value={apiKey} autocomplete="new-password" placeholder={data.settings.openrouter_configured ? 'Chave salva — preencha para substituir' : 'sk-or-v1-…'} /><small>A chave fica no espaço da sua conta e não é enviada ao navegador.</small></label><label class="field full-field"><span>ID do modelo OpenRouter</span><input bind:value={data.settings.model} placeholder="openai/gpt-4o-mini" /><small>Padrão: openai/gpt-4o-mini. O custo depende do modelo e do seu uso na OpenRouter.</small></label><div class="form-footer"><span>{data.settings.openrouter_configured ? 'Chave configurada.' : 'Ainda sem chave configurada.'}</span><button class="button button-primary" type="submit">Salvar IA</button></div></form>
          </div><aside class="settings-aside"><div class="panel data-management"><div class="eyebrow">SEUS DADOS</div><h2>Você decide.</h2><p>Exporte uma cópia legível dos seus registros ou apague todos os dados salvos na sua conta.</p><a class="button button-ghost export-link" href="/api/export">↓ Exportar meus dados</a><button class="button button-danger" onclick={wipeData} disabled={deleting}>{deleting ? 'Apagando…' : 'Apagar todos os dados'}</button></div><div class="privacy-note"><span>◇</span><p>O servidor aceita conexões locais (ou por proxy local). A chave da OpenRouter é enviada somente ao Norte para fazer chamadas à API.</p></div></aside></div>
        {/if}
      </div>
    {/if}
  </main>
</div>
{/if}

{#if showBlockForm}
  <div class="modal-backdrop" role="presentation" onclick={(e) => { if (e.target === e.currentTarget) showBlockForm = false; }} onkeydown={(e) => { if (e.key === 'Escape') showBlockForm = false; }}>
    <div class="modal" role="dialog" aria-modal="true" aria-labelledby="block-title" tabindex="-1"><div class="modal-heading"><div><div class="eyebrow">PLANEJAMENTO FLEXÍVEL</div><h2 id="block-title">{editingBlock ? 'Editar bloco' : 'Planejar um estudo'}</h2></div><button class="modal-close" onclick={() => showBlockForm = false} aria-label="Fechar">×</button></div>
      <form onsubmit={saveBlock}><div class="form-grid"><label class="field"><span>Matéria</span><select bind:value={blockForm.subject} required>{#if !data.subjects.some(item => item.name === blockForm.subject)}<option value={blockForm.subject}>{blockForm.subject} (fora das matérias atuais)</option>{/if}{#each data.subjects as subject}<option value={subject.name}>{subject.name}</option>{/each}</select></label><label class="field"><span>Data</span><input type="date" bind:value={blockForm.date} required /></label><label class="field"><span>Horário de início</span><input type="time" bind:value={blockForm.start} required /></label><label class="field"><span>Duração</span><select bind:value={blockForm.duration}><option value={25}>25 min</option><option value={40}>40 min</option><option value={50}>50 min</option><option value={60}>1 hora</option><option value={90}>1h30</option><option value={120}>2 horas</option></select></label><label class="field full-field"><span>Conteúdo ou intenção <em>opcional</em></span><input bind:value={blockForm.content} maxlength="200" placeholder="Ex.: funções do 1º grau" /></label>{#if editingBlock}<label class="field"><span>Status</span><select bind:value={blockForm.status}><option value="planned">Planejado</option><option value="done">Concluído</option><option value="postponed">Adiado</option><option value="cancelled">Cancelado</option></select></label>{/if}</div><div class="gentle-note modal-note"><span>♡</span> O plano é um guia, não uma cobrança.</div><div class="modal-actions"><button type="button" class="button button-ghost" onclick={() => showBlockForm = false}>Cancelar</button><button class="button button-primary" type="submit">{editingBlock ? 'Salvar alterações' : 'Adicionar bloco'}</button></div></form>
    </div>
  </div>
{/if}

{#if showSessionForm}
  <div class="modal-backdrop" role="presentation" onclick={(e) => { if (e.target === e.currentTarget) showSessionForm = false; }} onkeydown={(e) => { if (e.key === 'Escape') showSessionForm = false; }}>
    <div class="modal" role="dialog" aria-modal="true" aria-labelledby="session-title" tabindex="-1"><div class="modal-heading"><div><div class="eyebrow">REGISTRO REAL, SEM JULGAMENTO</div><h2 id="session-title">{editingSession ? 'Editar sessão' : 'Registrar estudo'}</h2></div><button class="modal-close" onclick={() => showSessionForm = false} aria-label="Fechar">×</button></div>
      <form onsubmit={saveSession}>{#if sessionForm.block_id}<div class="linked-block-note"><span>◷ Vinculado ao bloco de {formatDate(sessionForm.date)} às {sessionForm.start}</span><button type="button" class="text-button" onclick={() => sessionForm.block_id = 0}>Desvincular</button></div>{/if}<div class="form-grid"><label class="field"><span>Matéria</span><select bind:value={sessionForm.subject} required>{#if !data.subjects.some(item => item.name === sessionForm.subject)}<option value={sessionForm.subject}>{sessionForm.subject} (fora das matérias atuais)</option>{/if}{#each data.subjects as subject}<option value={subject.name}>{subject.name}</option>{/each}</select></label><label class="field"><span>Conteúdo estudado</span><input bind:value={sessionForm.content} maxlength="200" placeholder="Ex.: ecologia" /></label><label class="field"><span>Data</span><input type="date" bind:value={sessionForm.date} required /></label><label class="field"><span>Horário de início</span><input type="time" bind:value={sessionForm.start} required /></label><label class="field"><span>Duração em minutos</span><input type="number" min="5" max="720" step="5" bind:value={sessionForm.duration} required /></label><label class="field"><span>Tipo de atividade</span><select bind:value={sessionForm.activity}><option>Leitura</option><option>Aula</option><option>Revisão</option><option>Resumo</option><option>Redação</option><option>Outra</option></select></label><label class="field"><span>Foco percebido <em>opcional</em></span><select bind:value={sessionForm.focus}><option value={0}>Prefiro não avaliar</option><option value={1}>1 — baixo</option><option value={2}>2</option><option value={3}>3 — médio</option><option value={4}>4</option><option value={5}>5 — alto</option></select></label><label class="field"><span>Dificuldade percebida <em>opcional</em></span><select bind:value={sessionForm.difficulty}><option value={0}>Prefiro não avaliar</option><option value={1}>1 — leve</option><option value={2}>2</option><option value={3}>3 — média</option><option value={4}>4</option><option value={5}>5 — alta</option></select></label><label class="field full-field"><span>Observações <em>opcional</em></span><textarea bind:value={sessionForm.notes} rows="2" maxlength="1000" placeholder="Uma anotação para você…"></textarea></label></div><div class="gentle-note modal-note"><span>♡</span> Um registro descreve o que você fez; não mede o que aprendeu.</div><div class="modal-actions"><button type="button" class="button button-ghost" onclick={() => showSessionForm = false}>Cancelar</button><button class="button button-primary" type="submit">{editingSession ? 'Salvar alterações' : 'Salvar registro'}</button></div></form>
    </div>
  </div>
{/if}

{#if notice}<div class="toast" class:toast-error={error === notice}><span>{error === notice ? '!' : '✓'}</span>{notice}<button onclick={() => notice = ''} aria-label="Fechar aviso">×</button></div>{/if}
