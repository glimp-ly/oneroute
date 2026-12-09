const STORAGE_KEY = "oneroute_reviewer_session_v1";
const DOC_CACHE_TTL_MS = 120000;
const ALLOWED_DEEP_LINK_TABS = new Set(["driver", "identity", "reports", "tickets"]);
const ALLOWED_DEEP_LINK_SCOPES = new Set(["mine", "unassigned", "all"]);
const limaDateFormatter = new Intl.DateTimeFormat("es-PE", {
  timeZone: "America/Lima",
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit"
});

const state = {
  accessToken: "",
  refreshToken: "",
  user: null,
  roles: [],
  activeTab: "driver",
  scopeFilter: "mine",
  statusFilter: "pendiente",
  searchQuery: "",
  summary: null,
  availability: null,
  driverRequests: [],
  identityRequests: [],
  reportRequests: [],
  ticketRequests: [],
  reviewers: [],
  selectedId: null,
  busy: false,
  loadController: null,
  docCache: new Map(),
  docLoadingKey: null,
  pendingDeepLink: null
};

const els = {
  loginView: document.getElementById("login-view"),
  appView: document.getElementById("app-view"),
  loginForm: document.getElementById("login-form"),
  loginEmail: document.getElementById("login-email"),
  loginPassword: document.getElementById("login-password"),
  loginError: document.getElementById("login-error"),
  loginSubmit: document.getElementById("login-submit"),
  apiTargetLabel: document.getElementById("api-target-label"),
  availabilityChip: document.getElementById("availability-chip"),
  availabilityToggleBtn: document.getElementById("availability-toggle-btn"),
  reviewerBadge: document.getElementById("reviewer-badge"),
  refreshBtn: document.getElementById("refresh-btn"),
  logoutBtn: document.getElementById("logout-btn"),
  kpiDriverMine: document.getElementById("kpi-driver-mine"),
  kpiDniMine: document.getElementById("kpi-dni-mine"),
  kpiReportsMine: document.getElementById("kpi-reports-mine"),
  kpiTicketsMine: document.getElementById("kpi-tickets-mine"),
  kpiUnassignedTotal: document.getElementById("kpi-unassigned-total"),
  kpiDriverApproved: document.getElementById("kpi-driver-approved"),
  kpiReportsResolved: document.getElementById("kpi-reports-resolved"),
  tabButtons: Array.from(document.querySelectorAll(".tab-btn")),
  scopeGroup: document.getElementById("scope-group"),
  scopeButtons: Array.from(document.querySelectorAll(".scope-btn")),
  statusFilterGroup: document.getElementById("status-filter-group"),
  filterButtons: Array.from(document.querySelectorAll(".filter-btn")),
  searchInput: document.getElementById("search-input"),
  globalFeedback: document.getElementById("global-feedback"),
  splitPane: document.getElementById("split-pane"),
  queueTitle: document.getElementById("queue-title"),
  queueCount: document.getElementById("queue-count"),
  colSecondaryHeader: document.getElementById("col-secondary-header"),
  queueTbody: document.getElementById("queue-tbody"),
  queueEmpty: document.getElementById("queue-empty"),
  inspectorEmpty: document.getElementById("inspector-empty"),
  inspectorContent: document.getElementById("inspector-content"),
  teamPane: document.getElementById("team-pane"),
  teamCount: document.getElementById("team-count"),
  teamTbody: document.getElementById("team-tbody"),
  createReviewerForm: document.getElementById("create-reviewer-form"),
  createReviewerBtn: document.getElementById("create-reviewer-btn"),
  revNombres: document.getElementById("rev-nombres"),
  revApellidos: document.getElementById("rev-apellidos"),
  revCorreo: document.getElementById("rev-correo"),
  revTelefono: document.getElementById("rev-telefono"),
  revPassword: document.getElementById("rev-password"),
  revMax: document.getElementById("rev-max"),
  docModal: document.getElementById("doc-modal"),
  modalDocTitle: document.getElementById("modal-doc-title"),
  modalDocMeta: document.getElementById("modal-doc-meta"),
  modalDocExternal: document.getElementById("modal-doc-external"),
  modalDocBody: document.getElementById("modal-doc-body"),
  modalCloseBtn: document.getElementById("modal-close-btn")
};

let refreshSessionPromise = null;
let searchDebounceTimer = null;

function normalizeApiBase() {
  const FIXED_API_BASE = window.location.port === "8085" ? "http://localhost:8080/api/v1" : "/api/v1";
  return FIXED_API_BASE;
}

function saveSession() {
  localStorage.setItem(
    STORAGE_KEY,
    JSON.stringify({
      accessToken: state.accessToken,
      refreshToken: state.refreshToken,
      user: state.user,
      roles: state.roles
    })
  );
}

function clearSession() {
  if (state.loadController) {
    state.loadController.abort();
    state.loadController = null;
  }
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer);
    searchDebounceTimer = null;
  }
  closeDocumentModal();
  state.docCache.clear();
  state.docLoadingKey = null;
  state.accessToken = "";
  state.refreshToken = "";
  state.user = null;
  state.roles = [];
  state.driverRequests = [];
  state.identityRequests = [];
  state.reportRequests = [];
  state.ticketRequests = [];
  state.reviewers = [];
  state.summary = null;
  state.availability = null;
  state.selectedId = null;
  state.scopeFilter = "mine";
  state.searchQuery = "";
  els.inspectorContent.replaceChildren();
  els.inspectorContent.hidden = true;
  els.inspectorEmpty.hidden = false;
  els.queueTbody.replaceChildren();
  els.teamTbody.replaceChildren();
  els.loginPassword.value = "";
  els.searchInput.value = "";
  localStorage.removeItem(STORAGE_KEY);
}

function getDocCacheKey(kind, id) {
  return `${kind}:${id}`;
}

function getCachedDocs(kind, id) {
  const key = getDocCacheKey(kind, id);
  const entry = state.docCache.get(key);
  if (!entry) return null;
  if (Date.now() > entry.expiresAt) {
    state.docCache.delete(key);
    return null;
  }
  return entry.data;
}

function setCachedDocs(kind, id, data) {
  const key = getDocCacheKey(kind, id);
  state.docCache.set(key, {
    expiresAt: Date.now() + DOC_CACHE_TTL_MS,
    data
  });
}

function clearOtherTabQueues(activeTab) {
  if (activeTab !== "driver") state.driverRequests = [];
  if (activeTab !== "identity") state.identityRequests = [];
  if (activeTab !== "reports") state.reportRequests = [];
  if (activeTab !== "tickets") state.ticketRequests = [];
}

async function loadItemDocuments(kind, id) {
  const key = getDocCacheKey(kind, id);
  if (state.docLoadingKey === key) return;
  state.docLoadingKey = key;
  renderInspector();
  showFeedback("");
  try {
    const endpoint =
      kind === "driver"
        ? `/admin/driver/requests/${encodeURIComponent(id)}/documents`
        : kind === "identity"
          ? `/admin/identity/requests/${encodeURIComponent(id)}/documents`
          : `/admin/reports/${encodeURIComponent(id)}/documents`;
    const data = await apiRequest(endpoint);
    setCachedDocs(kind, id, data || {});
  } catch (err) {
    showFeedback(err.message || "No se pudieron cargar los documentos privados.", "error");
  } finally {
    if (state.docLoadingKey === key) {
      state.docLoadingKey = null;
    }
    renderInspector();
  }
}

function hasReviewerRole(roles) {
  return Array.isArray(roles) && roles.some((r) => r === "admin" || r === "moderador" || r === "soporte");
}

function isAdmin() {
  return state.roles.includes("admin");
}

function canInspectIdentityAndDrivers() {
  return state.roles.includes("admin") || state.roles.includes("moderador");
}

function showFeedback(message, kind = "success") {
  if (!message) {
    els.globalFeedback.hidden = true;
    els.globalFeedback.textContent = "";
    els.globalFeedback.className = "feedback-bar";
    return;
  }
  els.globalFeedback.hidden = false;
  els.globalFeedback.textContent = message;
  els.globalFeedback.className = `feedback-bar ${kind}`;
}

function setLoginError(message) {
  if (!message) {
    els.loginError.hidden = true;
    els.loginError.textContent = "";
    return;
  }
  els.loginError.hidden = false;
  els.loginError.textContent = message;
}

async function apiRequest(path, options = {}, allowRefresh = true) {
  const base = normalizeApiBase();
  const headers = {
    "Content-Type": "application/json",
    ...(options.headers || {})
  };
  if (state.accessToken) {
    headers.Authorization = `Bearer ${state.accessToken}`;
  }
  const resp = await fetch(`${base}${path}`, {
    ...options,
    headers,
    signal: options.signal
  });

  if (resp.status === 401 && allowRefresh && state.refreshToken) {
    const refreshed = await tryRefreshSession();
    if (refreshed) {
      return apiRequest(path, options, false);
    }
    clearSession();
    renderAuthGate();
    throw new Error("Tu sesion expiro. Vuelve a ingresar.");
  }

  let body = null;
  try {
    body = await resp.json();
  } catch {
    body = null;
  }

  if (!resp.ok || (body && body.success === false)) {
    const msg = body?.error?.message || `Error HTTP ${resp.status}`;
    throw new Error(msg);
  }
  return body?.data ?? null;
}

async function tryRefreshSession() {
  if (!state.refreshToken) return false;
  if (refreshSessionPromise) return refreshSessionPromise;

  const base = normalizeApiBase();
  refreshSessionPromise = (async () => {
    try {
      const resp = await fetch(`${base}/auth/refresh`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ refresh_token: state.refreshToken })
      });
      if (!resp.ok) return false;
      const payload = await resp.json();
      if (!payload?.success || !payload?.data?.access_token) return false;
      state.accessToken = payload.data.access_token;
      state.refreshToken = payload.data.refresh_token || state.refreshToken;
      saveSession();
      return true;
    } catch {
      return false;
    } finally {
      refreshSessionPromise = null;
    }
  })();

  return refreshSessionPromise;
}

function syncRoleControls() {
  const admin = isAdmin();
  const canVerify = canInspectIdentityAndDrivers();

  for (const btn of els.tabButtons) {
    const tab = btn.dataset.tab;
    if (tab === "driver" || tab === "identity") {
      btn.hidden = !canVerify;
    } else if (tab === "team") {
      btn.hidden = !admin;
    } else {
      btn.hidden = false;
    }
  }

  const currentTabBtn = els.tabButtons.find((b) => b.dataset.tab === state.activeTab);
  if (!currentTabBtn || currentTabBtn.hidden) {
    const fallback = els.tabButtons.find((b) => !b.hidden);
    state.activeTab = fallback ? fallback.dataset.tab : "reports";
  }

  for (const btn of els.tabButtons) {
    const isActive = btn.dataset.tab === state.activeTab;
    btn.classList.toggle("active", isActive);
    btn.setAttribute("aria-selected", String(isActive));
  }

  if (!admin) {
    state.scopeFilter = "mine";
  }
  for (const btn of els.scopeButtons) {
    const scope = btn.dataset.scope;
    btn.hidden = !admin && scope !== "mine";
    btn.classList.toggle("active", scope === state.scopeFilter);
  }

  const isTeam = state.activeTab === "team";
  els.splitPane.hidden = isTeam;
  els.teamPane.hidden = !isTeam;
  els.scopeGroup.hidden = isTeam;
  els.statusFilterGroup.hidden = isTeam;
  els.searchInput.parentElement.hidden = isTeam;
}

function renderAuthGate() {
  const loggedIn = Boolean(state.accessToken) && hasReviewerRole(state.roles);
  els.loginView.hidden = loggedIn;
  els.appView.hidden = !loggedIn;
  if (loggedIn) {
    const fullName = [state.user?.nombres, state.user?.apellidos].filter(Boolean).join(" ") || state.user?.correo || "Revisor";
    const rolesLabel = state.roles.join(", ");
    els.reviewerBadge.textContent = `${fullName} (${rolesLabel})`;
    els.apiTargetLabel.textContent = `Conectado al backend interno (${normalizeApiBase()})`;
    syncRoleControls();
  }
}

function formatDate(iso) {
  if (!iso) return "-";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return limaDateFormatter.format(d);
}

function formatStatusLabel(status) {
  switch ((status || "").toLowerCase()) {
    case "pendiente":
      return "Pendiente";
    case "en_revision":
      return "En revision";
    case "aprobado":
      return "Aprobado";
    case "vigente":
      return "Vigente";
    case "rechazado":
      return "Rechazado";
    case "vencido":
      return "Vencido";
    case "recibido":
      return "Recibido";
    case "esperando_descargo":
      return "Esperando descargo";
    case "resuelto":
      return "Resuelto";
    case "resuelta":
      return "Resuelta";
    case "archivado":
      return "Archivado";
    case "archivada":
      return "Archivada";
    case "abierta":
      return "Abierta";
    case "abierto":
      return "Abierto";
    case "en_proceso":
      return "En proceso";
    case "esperando_usuario":
      return "Esperando usuario";
    case "cerrado":
      return "Cerrado";
    default:
      return status || "-";
  }
}

function formatDocType(tipo) {
  switch ((tipo || "").toLowerCase()) {
    case "dni":
      return "DNI (Documento Nacional de Identidad)";
    case "dni_frente":
      return "DNI - Anverso (Frente)";
    case "dni_reverso":
      return "DNI - Reverso (Atras)";
    case "licencia":
      return "Licencia de conducir";
    case "soat":
      return "SOAT vigente";
    case "tarjeta_propiedad":
      return "Tarjeta de propiedad vehicular";
    default:
      return tipo || "Documento";
  }
}

function isPdfUrl(url) {
  const clean = (url || "").split("?")[0].toLowerCase();
  return clean.endsWith(".pdf");
}

function createEl(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined && text !== null) node.textContent = String(text);
  return node;
}

function createStatusPill(status) {
  const normalized = (status || "").toLowerCase().replace(/[^a-z0-9_]/g, "");
  return createEl("span", `status-pill status-${normalized}`, formatStatusLabel(status));
}

function renderAvailability() {
  const av = state.availability || state.summary?.mi_disponibilidad;
  if (!av) {
    els.availabilityChip.textContent = "Sin estado";
    els.availabilityChip.className = "availability-pill pausa";
    els.availabilityToggleBtn.disabled = true;
    return;
  }
  els.availabilityToggleBtn.disabled = state.busy;
  if (av.disponible) {
    els.availabilityChip.textContent = `Disponible | Carga ${av.carga_activa}/${av.max_pendientes}`;
    els.availabilityChip.className = "availability-pill disponible";
    els.availabilityToggleBtn.textContent = "Pausar cola";
  } else {
    els.availabilityChip.textContent = `En pausa | Carga ${av.carga_activa}/${av.max_pendientes}`;
    els.availabilityChip.className = "availability-pill pausa";
    els.availabilityToggleBtn.textContent = "Activar disponibilidad";
  }
}

function renderSummary() {
  const s = state.summary;
  els.kpiDriverMine.textContent = s ? s.mis_conductores_pendientes : "-";
  els.kpiDniMine.textContent = s ? s.mis_dni_pendientes : "-";
  els.kpiReportsMine.textContent = s ? s.mis_reportes_pendientes : "-";
  els.kpiTicketsMine.textContent = s ? (s.mis_tickets_pendientes ?? 0) : "-";
  const unassignedTotal = s
    ? (s.cola_conductores_sin_asignar || 0) +
      (s.cola_dni_sin_asignar || 0) +
      (s.cola_reportes_sin_asignar || 0) +
      (s.cola_tickets_sin_asignar || 0)
    : "-";
  els.kpiUnassignedTotal.textContent = unassignedTotal;
  els.kpiDriverApproved.textContent = s ? s.conductor_aprobados : "-";
  els.kpiReportsResolved.textContent = s ? s.reportes_resueltos : "-";
  renderAvailability();
}

function reportsFilterQueryValue() {
  switch (state.statusFilter) {
    case "pendiente":
      return "pendiente";
    case "aprobado":
      return "resuelto";
    case "rechazado":
      return "archivado";
    case "todos":
      return "todos";
    default:
      return "pendiente";
  }
}

function ticketsFilterQueryValue() {
  switch (state.statusFilter) {
    case "pendiente":
      return "pendiente";
    case "aprobado":
      return "resuelto";
    case "rechazado":
      return "cerrado";
    case "todos":
      return "todos";
    default:
      return "pendiente";
  }
}

function getFilteredItems() {
  const q = state.searchQuery.trim().toLowerCase();
  let list = [];
  if (state.activeTab === "driver") {
    list = state.driverRequests;
  } else if (state.activeTab === "identity") {
    list = state.identityRequests;
  } else if (state.activeTab === "reports") {
    list = state.reportRequests;
  } else if (state.activeTab === "tickets") {
    list = state.ticketRequests;
  }
  if (!q) return list;

  return list.filter((item) => {
    const sol = item.solicitante || {};
    const rep1 = item.reportante || {};
    const rep2 = item.reportado || {};
    const fields = [
      sol.nombres,
      sol.apellidos,
      sol.correo,
      sol.telefono,
      item.numero_documento,
      item.identidad?.numero_documento,
      item.vehiculo?.placa,
      item.vehiculo?.marca,
      item.vehiculo?.modelo,
      item.categoria_nombre,
      item.codigo,
      item.categoria,
      item.asunto,
      item.prioridad,
      item.descripcion,
      rep1.nombres,
      rep1.apellidos,
      rep1.correo,
      rep2.nombres,
      rep2.apellidos,
      rep2.correo
    ];
    return fields.some((val) => String(val || "").toLowerCase().includes(q));
  });
}

function formatAssigneeLine(assignee, fallbackLabel = "En cola sin asignar") {
  if (!assignee) return fallbackLabel;
  const full = [assignee.nombres, assignee.apellidos].filter(Boolean).join(" ").trim();
  return full || assignee.correo || fallbackLabel;
}

function renderQueue() {
  if (state.activeTab === "team") return;
  const items = getFilteredItems();

  if (state.activeTab === "driver") {
    els.queueTitle.textContent = "Postulaciones de conductor";
    els.colSecondaryHeader.textContent = "Vehiculo y DNI";
  } else if (state.activeTab === "identity") {
    els.queueTitle.textContent = "Verificaciones de DNI";
    els.colSecondaryHeader.textContent = "Documento";
  } else if (state.activeTab === "tickets") {
    els.queueTitle.textContent = "Tickets de soporte";
    els.colSecondaryHeader.textContent = "Ticket y categoria";
  } else {
    els.queueTitle.textContent = "Reclamos y reportes";
    els.colSecondaryHeader.textContent = "Categoria y partes";
  }
  els.queueCount.textContent = String(items.length);

  els.queueTbody.replaceChildren();
  els.queueEmpty.hidden = items.length > 0;

  if (state.selectedId && !items.some((i) => i.id === state.selectedId)) {
    state.selectedId = null;
  }

  for (const item of items) {
    const tr = document.createElement("tr");
    tr.className = `queue-row${item.id === state.selectedId ? " selected" : ""}`;
    tr.addEventListener("click", () => {
      state.selectedId = item.id;
      const prevSelected = els.queueTbody.querySelector("tr.queue-row.selected");
      if (prevSelected && prevSelected !== tr) {
        prevSelected.classList.remove("selected");
      }
      tr.classList.add("selected");
      renderInspector();
    });

    const tdPrimary = document.createElement("td");
    const tdSecondary = document.createElement("td");
    const tdStatus = document.createElement("td");
    const tdDate = document.createElement("td");

    if (state.activeTab === "reports") {
      const rep1 = item.reportante || {};
      const rep2 = item.reportado || {};
      const rep1Name = [rep1.nombres, rep1.apellidos].filter(Boolean).join(" ") || rep1.correo || "-";
      const rep2Name = [rep2.nombres, rep2.apellidos].filter(Boolean).join(" ") || rep2.correo || "-";
      tdPrimary.append(
        createEl("div", "row-primary", `${rep1Name} -> ${rep2Name}`),
        createEl("div", "row-secondary", `${rep1.correo || "-"} vs ${rep2.correo || "-"}`)
      );
      tdSecondary.append(
        createEl("div", "row-primary", `${item.categoria_nombre || "Reporte"}${item.es_grave ? " (Grave)" : ""}`),
        createEl("div", "row-secondary", `${(item.evidencias || []).length} evidencia(s), ${(item.descargos || []).length} descargo(s)`)
      );
      tdStatus.append(createStatusPill(item.estado));
      const inv = item.investigacion;
      const respLabel = inv?.responsable_nombre || inv?.responsable_correo || "En cola sin asignar";
      tdDate.append(
        createEl("div", "row-secondary", respLabel),
        createEl("div", "row-secondary", formatDate(item.created_at))
      );
    } else if (state.activeTab === "tickets") {
      const sol = item.solicitante || {};
      const fullName = [sol.nombres, sol.apellidos].filter(Boolean).join(" ") || sol.correo || "Sin nombre";
      tdPrimary.append(
        createEl("div", "row-primary", fullName),
        createEl("div", "row-secondary", sol.correo || "-")
      );
      tdSecondary.append(
        createEl("div", "row-primary", `#${item.codigo || "-"} - ${item.asunto || "Sin asunto"}`),
        createEl(
          "div",
          "row-secondary",
          `${item.categoria || "-"} | Prioridad: ${item.prioridad || "-"} | ${(item.mensajes || []).length} msg`
        )
      );
      tdStatus.append(createStatusPill(item.estado));
      tdDate.append(
        createEl("div", "row-secondary", formatAssigneeLine(item.asignado_a)),
        createEl("div", "row-secondary", formatDate(item.updated_at || item.created_at))
      );
    } else {
      const isDriver = state.activeTab === "driver";
      const sol = item.solicitante || {};
      const fullName = [sol.nombres, sol.apellidos].filter(Boolean).join(" ") || "Sin nombre";
      tdPrimary.append(
        createEl("div", "row-primary", fullName),
        createEl("div", "row-secondary", sol.correo || "-")
      );
      if (isDriver) {
        const car = item.vehiculo;
        const carLine = car
          ? `${car.placa} - ${car.marca} ${car.modelo}${car.color ? ` (${car.color})` : ""}`
          : "Sin vehiculo";
        const dniLine = item.identidad ? `DNI ${item.identidad.numero_documento} (${formatStatusLabel(item.identidad.estado)})` : "Sin DNI";
        tdSecondary.append(
          createEl("div", "row-primary", carLine),
          createEl("div", "row-secondary", dniLine)
        );
      } else {
        tdSecondary.append(
          createEl("div", "row-primary", `${item.tipo_documento || "DNI"} ${item.numero_documento || ""}`),
          createEl("div", "row-secondary", `${(item.documentos || []).length} archivo(s)`)
        );
      }
      tdStatus.append(createStatusPill(item.estado));
      const dateVal = isDriver ? item.presentado_at : item.created_at;
      tdDate.append(
        createEl("div", "row-secondary", formatAssigneeLine(item.asignado_a)),
        createEl("div", "row-secondary", formatDate(dateVal))
      );
    }

    tr.append(tdPrimary, tdSecondary, tdStatus, tdDate);
    els.queueTbody.append(tr);
  }
}

function buildDetailItem(label, value) {
  const wrap = createEl("div", "detail-item");
  wrap.append(
    createEl("span", "", label),
    createEl("strong", "", value || "-")
  );
  return wrap;
}

function buildDocumentCard(doc) {
  const card = createEl("div", "doc-card");
  const head = createEl("div", "doc-card-head");
  head.append(
    createEl("span", "doc-card-title", formatDocType(doc.tipo)),
    createStatusPill(doc.estado || "vigente")
  );
  card.append(head);

  if (doc.descripcion) {
    card.append(createEl("div", "muted-text", doc.descripcion));
  } else if (doc.created_at) {
    card.append(createEl("div", "muted-text", `Subido: ${formatDate(doc.created_at)}`));
  }

  if (doc.url) {
    const actions = createEl("div", "doc-card-actions");
    const previewBtn = createEl("button", "btn btn-secondary", "Previsualizar");
    previewBtn.type = "button";
    previewBtn.addEventListener("click", () => openDocumentModal(doc));

    const extLink = createEl("a", "btn btn-ghost", "Abrir R2");
    extLink.href = doc.url;
    extLink.target = "_blank";
    extLink.rel = "noopener noreferrer";

    actions.append(previewBtn, extLink);
    card.append(actions);
  } else {
    card.append(createEl("div", "muted-text", "Sin URL firmada disponible"));
  }

  return card;
}

function buildOnDemandDocsBox(kind, itemId, summaryText, buttonLabel) {
  const box = createEl("div", "doc-card");
  const loading = state.docLoadingKey === getDocCacheKey(kind, itemId);
  box.append(createEl("div", "muted-text", summaryText));
  const actions = createEl("div", "doc-card-actions");
  const loadBtn = createEl(
    "button",
    "btn btn-primary",
    loading ? "Cargando desde R2..." : buttonLabel
  );
  loadBtn.type = "button";
  loadBtn.disabled = loading || state.busy;
  loadBtn.addEventListener("click", () => loadItemDocuments(kind, itemId));
  actions.append(loadBtn);
  box.append(actions);
  return box;
}

function buildAdminAssignSection(kind, itemId, currentAssigneeId, isOpen) {
  if (!isAdmin() || !isOpen) return null;
  const sec = createEl("section", "inspector-section");
  sec.append(createEl("h4", "section-title", "Asignacion de revisor (Admin)"));
  const row = createEl("div", "assign-row");

  const field = createEl("label", "field");
  field.append(createEl("span", "", "Revisor responsable"));
  const select = document.createElement("select");

  const emptyOpt = document.createElement("option");
  emptyOpt.value = "";
  emptyOpt.textContent = "En cola sin asignar";
  select.append(emptyOpt);

  const eligibleRoles = kind === "reports" || kind === "tickets"
    ? ["admin", "moderador", "soporte"]
    : ["admin", "moderador"];
  for (const rev of state.reviewers) {
    if (!rev.roles?.some((r) => eligibleRoles.includes(r))) continue;
    const opt = document.createElement("option");
    opt.value = rev.usuario_id;
    const statusTag = rev.disponible ? "Disp." : "Pausa";
    opt.textContent = `${rev.nombres} ${rev.apellidos} (${statusTag} ${rev.carga_total}/${rev.max_pendientes})`;
    if (currentAssigneeId && currentAssigneeId === rev.usuario_id) {
      opt.selected = true;
    }
    select.append(opt);
  }
  field.append(select);

  const assignBtn = createEl("button", "btn btn-secondary", "Reasignar");
  assignBtn.type = "button";
  assignBtn.disabled = state.busy;
  assignBtn.addEventListener("click", async () => {
    if (state.busy) return;
    const val = select.value.trim();
    state.busy = true;
    showFeedback("");
    try {
      const endpoint =
        kind === "driver"
          ? `/admin/driver/${encodeURIComponent(itemId)}/assign`
          : kind === "identity"
            ? `/admin/identity/${encodeURIComponent(itemId)}/assign`
            : kind === "reports"
              ? `/admin/reports/${encodeURIComponent(itemId)}/assign`
              : `/admin/tickets/${encodeURIComponent(itemId)}/assign`;
      await apiRequest(endpoint, {
        method: "PATCH",
        body: JSON.stringify({ revisor_id: val || null })
      });
      showFeedback(val ? "Asignacion actualizada correctamente." : "Devuelto a la cola sin asignar.", "success");
      state.docCache.delete(getDocCacheKey(kind, itemId));
      await loadDashboardData();
    } catch (err) {
      showFeedback(err.message || "No se pudo reasignar el caso.", "error");
    } finally {
      state.busy = false;
    }
  });

  row.append(field, assignBtn);
  sec.append(row);
  return sec;
}

function renderReportInspector(item) {
  const rep1 = item.reportante || {};
  const rep2 = item.reportado || {};
  const rep1Name = [rep1.nombres, rep1.apellidos].filter(Boolean).join(" ") || rep1.correo || "-";
  const rep2Name = [rep2.nombres, rep2.apellidos].filter(Boolean).join(" ") || rep2.correo || "-";

  const headSec = createEl("section", "inspector-section");
  const headRow = createEl("div", "inspector-head");
  const headLeft = document.createElement("div");
  headLeft.append(
    createEl("h3", "", `${item.categoria_nombre || "Reclamo"}`),
    createEl("div", "muted-text", `${rep1Name} (${rep1.correo || "-"}) reporto a ${rep2Name} (${rep2.correo || "-"})`)
  );
  const pillBox = createEl("div", "role-badges");
  if (item.es_grave) {
    pillBox.append(createEl("span", "status-pill status-grave", "Grave"));
  }
  pillBox.append(createStatusPill(item.estado));
  headRow.append(headLeft, pillBox);
  headSec.append(headRow);
  els.inspectorContent.append(headSec);

  const metaSec = createEl("section", "inspector-section");
  metaSec.append(createEl("h4", "section-title", "Detalle del reclamo"));
  const metaGrid = createEl("div", "detail-grid");
  const inv = item.investigacion;
  const respText = inv?.responsable_nombre
    ? `${inv.responsable_nombre} (${inv.responsable_correo || ""})`
    : "En cola sin asignar";
  metaGrid.append(
    buildDetailItem("ID reporte", item.id),
    buildDetailItem("Fecha de creacion", formatDate(item.created_at)),
    buildDetailItem("ID viaje / reserva", `${item.viaje_id} / ${item.reserva_id}`),
    buildDetailItem("Revisor asignado", respText),
    buildDetailItem("Estado investigacion", formatStatusLabel(inv?.estado || "abierta")),
    buildDetailItem("Finalizada", formatDate(inv?.finalizada_at))
  );
  metaSec.append(metaGrid);
  const spDesc = document.createElement("div");
  spDesc.style.height = "10px";
  metaSec.append(spDesc);
  const descBox = createEl("div", "thread-item");
  descBox.append(
    createEl("div", "thread-item-head", "Descripcion original del reportante (inmutable)"),
    createEl("p", "", item.descripcion || "-")
  );
  metaSec.append(descBox);
  els.inspectorContent.append(metaSec);

  const assignSec = buildAdminAssignSection(
    "reports",
    item.id,
    inv?.responsable_id || null,
    item.estado !== "resuelto" && item.estado !== "archivado"
  );
  if (assignSec) els.inspectorContent.append(assignSec);

  const evSec = createEl("section", "inspector-section");
  evSec.append(createEl("h4", "section-title", "Evidencias del reporte (Cloudflare R2)"));
  const cachedDocs = getCachedDocs("reports", item.id);
  const evidences = Array.isArray(cachedDocs?.evidencias) ? cachedDocs.evidencias : (item.evidencias || []);
  const descargos = Array.isArray(cachedDocs?.descargos) ? cachedDocs.descargos : (item.descargos || []);
  const descargoAttachmentCount = descargos.reduce(
    (acc, d) => acc + (Array.isArray(d.evidencias) ? d.evidencias.length : 0),
    0
  );
  const hasLoadedEvidences =
    Boolean(cachedDocs) ||
    evidences.some((ev) => Boolean(ev.archivo)) ||
    descargos.some((d) => Array.isArray(d.evidencias) && d.evidencias.some((u) => Boolean(u)));

  if (evidences.length === 0 && descargoAttachmentCount === 0) {
    evSec.append(createEl("div", "muted-text", "No se adjuntaron evidencias en este reclamo."));
  } else if (!hasLoadedEvidences) {
    const parts = [];
    if (evidences.length > 0) {
      const typesSummary = evidences.map((ev) => ev.tipo_archivo || "Evidencia").join(", ");
      parts.push(`${evidences.length} evidencia(s) del reporte (${typesSummary})`);
    }
    if (descargoAttachmentCount > 0) {
      parts.push(`${descargoAttachmentCount} adjunto(s) en descargos`);
    }
    evSec.append(
      buildOnDemandDocsBox(
        "reports",
        item.id,
        `${parts.join(" y ")} disponible(s) bajo demanda.`,
        "Cargar evidencias privadas (R2)"
      )
    );
  } else if (evidences.length === 0) {
    evSec.append(createEl("div", "muted-text", "Sin evidencias iniciales en el reporte (revisa adjuntos en descargos)."));
  } else {
    const grid = createEl("div", "docs-grid");
    for (const ev of evidences) {
      grid.append(buildDocumentCard({
        id: ev.id,
        tipo: ev.tipo_archivo || "Evidencia",
        estado: "vigente",
        url: ev.archivo,
        descripcion: ev.descripcion,
        created_at: ev.created_at
      }));
    }
    evSec.append(grid);
  }
  els.inspectorContent.append(evSec);

  const defSec = createEl("section", "inspector-section");
  defSec.append(createEl("h4", "section-title", "Descargos y comunicaciones"));
  const thread = createEl("div", "thread-list");
  for (const d of descargos) {
    const card = createEl("div", "thread-item");
    const head = createEl("div", "thread-item-head");
    head.append(createEl("strong", "", "Descargo del usuario reportado"), createEl("span", "", formatDate(d.presentado_at)));
    card.append(head, createEl("p", "", d.mensaje));
    if (Array.isArray(d.evidencias) && d.evidencias.length > 0) {
      const signedUrls = d.evidencias.filter((url) => Boolean(url));
      if (signedUrls.length > 0) {
        const links = createEl("div", "doc-card-actions");
        signedUrls.forEach((url, idx) => {
          const previewBtn = createEl("button", "btn btn-secondary", `Previsualizar #${idx + 1}`);
          previewBtn.type = "button";
          previewBtn.addEventListener("click", () =>
            openDocumentModal({
              tipo: `Adjunto descargo #${idx + 1}`,
              estado: "vigente",
              url
            })
          );
          const a = createEl("a", "btn btn-ghost", `Abrir R2 #${idx + 1}`);
          a.href = url;
          a.target = "_blank";
          a.rel = "noopener noreferrer";
          links.append(previewBtn, a);
        });
        card.append(links);
      } else {
        card.append(
          createEl(
            "div",
            "muted-text",
            `${d.evidencias.length} adjunto(s) privado(s) disponible(s) al cargar evidencias (R2).`
          )
        );
      }
    }
    thread.append(card);
  }
  for (const c of item.comunicaciones || []) {
    const card = createEl("div", "thread-item");
    const head = createEl("div", "thread-item-head");
    head.append(createEl("strong", "", `${c.autor || "Revisor"} (${c.tipo})`), createEl("span", "", formatDate(c.created_at)));
    card.append(head, createEl("p", "", c.mensaje));
    thread.append(card);
  }
  if (thread.children.length === 0) {
    defSec.append(createEl("div", "muted-text", "Sin descargos ni notas registradas aun."));
  } else {
    defSec.append(thread);
  }
  els.inspectorContent.append(defSec);

  const decSec = createEl("section", "inspector-section");
  decSec.append(createEl("h4", "section-title", "Dictamen sobre el reclamo"));
  if (item.estado === "resuelto" || item.estado === "archivado") {
    decSec.append(
      createEl(
        "div",
        "muted-text",
        `Reclamo cerrado (${formatStatusLabel(item.estado)}).${inv?.conclusion ? ` Conclusion: ${inv.conclusion}` : ""}`
      )
    );
    els.inspectorContent.append(decSec);
    return;
  }

  const concField = createEl("label", "field");
  concField.append(createEl("span", "", "Conclusion / Resolucion (obligatoria para resolver o archivar)"));
  const concInput = document.createElement("textarea");
  concInput.rows = 3;
  concInput.value = inv?.conclusion || "";
  concInput.placeholder = "Describe los hallazgos, evidencias verificadas y medida aplicada.";
  concField.append(concInput);
  decSec.append(concField);

  const sp = document.createElement("div");
  sp.style.height = "8px";
  decSec.append(sp);

  const noteField = createEl("label", "field");
  noteField.append(createEl("span", "", "Nota interna para historial (opcional)"));
  const noteInput = document.createElement("input");
  noteInput.type = "text";
  noteInput.placeholder = "Ej. Se solicito descargo adicional o evidencia de viaje";
  noteField.append(noteInput);
  decSec.append(noteField);

  const btnRow = createEl("div", "decision-actions");
  const reviewBtn = createEl("button", "btn btn-secondary", "En revision");
  reviewBtn.type = "button";
  const defenseBtn = createEl("button", "btn btn-secondary", "Esperando descargo");
  defenseBtn.type = "button";
  const resolveBtn = createEl("button", "btn btn-approve", "Resolver reclamo");
  resolveBtn.type = "button";
  const archiveBtn = createEl("button", "btn btn-reject", "Archivar");
  archiveBtn.type = "button";

  reviewBtn.addEventListener("click", () => submitReportDecision(item.id, "en_revision", concInput.value, noteInput.value));
  defenseBtn.addEventListener("click", () => submitReportDecision(item.id, "esperando_descargo", concInput.value, noteInput.value));
  resolveBtn.addEventListener("click", () => submitReportDecision(item.id, "resuelto", concInput.value, noteInput.value));
  archiveBtn.addEventListener("click", () => submitReportDecision(item.id, "archivado", concInput.value, noteInput.value));

  btnRow.append(reviewBtn, defenseBtn, resolveBtn, archiveBtn);
  decSec.append(btnRow);
  els.inspectorContent.append(decSec);
}

function formatTicketMessageAuthor(msg, item, solName) {
  if (msg.autor_nombre) return msg.autor_nombre;
  if (msg.autor) {
    if (typeof msg.autor === "string") return msg.autor;
    const full = [msg.autor.nombres, msg.autor.apellidos].filter(Boolean).join(" ").trim();
    if (full) return full;
    if (msg.autor.correo) return msg.autor.correo;
  }
  const sol = item.solicitante || {};
  const solId = sol.id || sol.usuario_id || item.usuario_id;
  if (msg.es_staff === false || (msg.autor_id && solId && msg.autor_id === solId)) {
    return `${solName} (Solicitante)`;
  }
  return "Soporte / Revisor";
}

function renderTicketInspector(item) {
  const sol = item.solicitante || {};
  const solName = [sol.nombres, sol.apellidos].filter(Boolean).join(" ") || sol.correo || "Sin nombre";
  const assigneeId = item.asignado_a?.id || item.asignado_a?.usuario_id || null;

  const headSec = createEl("section", "inspector-section");
  const headRow = createEl("div", "inspector-head");
  const headLeft = document.createElement("div");
  headLeft.append(
    createEl("h3", "", `Ticket #${item.codigo || "-"} - ${item.asunto || "Sin asunto"}`),
    createEl("div", "muted-text", `${solName} (${sol.correo || "-"})`)
  );
  headRow.append(headLeft, createStatusPill(item.estado));
  headSec.append(headRow);
  els.inspectorContent.append(headSec);

  const metaSec = createEl("section", "inspector-section");
  metaSec.append(createEl("h4", "section-title", "Detalle del ticket"));
  const metaGrid = createEl("div", "detail-grid");
  const solicitanteText = [solName, sol.correo || "-", sol.telefono || "Sin telefono"].join(" | ");
  metaGrid.append(
    buildDetailItem("Codigo", item.codigo || "-"),
    buildDetailItem("Categoria", item.categoria || "-"),
    buildDetailItem("Prioridad", item.prioridad || "-"),
    buildDetailItem("Estado", formatStatusLabel(item.estado)),
    buildDetailItem("Creado", formatDate(item.created_at)),
    buildDetailItem("Actualizado", formatDate(item.updated_at)),
    buildDetailItem("Cerrado", formatDate(item.cerrado_at)),
    buildDetailItem("Solicitante", solicitanteText),
    buildDetailItem("Asignado a", formatAssigneeLine(item.asignado_a))
  );
  metaSec.append(metaGrid);
  els.inspectorContent.append(metaSec);

  const descSec = createEl("section", "inspector-section");
  descSec.append(createEl("h4", "section-title", "Descripcion del ticket"));
  const descBox = createEl("div", "thread-item");
  descBox.append(
    createEl("div", "thread-item-head", `Enviado por ${solName}`),
    createEl("p", "", item.descripcion || "-")
  );
  descSec.append(descBox);
  els.inspectorContent.append(descSec);

  const assignSec = buildAdminAssignSection("tickets", item.id, assigneeId, true);
  if (assignSec) els.inspectorContent.append(assignSec);

  const msgSec = createEl("section", "inspector-section");
  msgSec.append(createEl("h4", "section-title", "Historial de conversacion y notas"));
  const mensajes = Array.isArray(item.mensajes) ? item.mensajes : [];
  if (mensajes.length === 0) {
    msgSec.append(createEl("div", "muted-text", "Sin mensajes ni notas registradas aun."));
  } else {
    const thread = createEl("div", "thread-list");
    for (const msg of mensajes) {
      const card = createEl("div", "thread-item");
      const head = createEl("div", "thread-item-head");
      const authorLabel = formatTicketMessageAuthor(msg, item, solName);
      const visibilityTag = msg.interno ? "[Interno]" : "[Publico]";
      head.append(
        createEl("strong", "", `${visibilityTag} ${authorLabel}`),
        createEl("span", "", formatDate(msg.created_at))
      );
      card.append(head, createEl("p", "", msg.mensaje || "-"));
      if (Array.isArray(msg.adjuntos) && msg.adjuntos.length > 0) {
        const links = createEl("div", "doc-card-actions");
        msg.adjuntos.forEach((adj, idx) => {
          if (typeof adj === "string" && /^https?:\/\//i.test(adj)) {
            const previewBtn = createEl("button", "btn btn-secondary", `Previsualizar #${idx + 1}`);
            previewBtn.type = "button";
            previewBtn.addEventListener("click", () =>
              openDocumentModal({
                tipo: `Adjunto ticket #${idx + 1}`,
                estado: "vigente",
                url: adj
              })
            );
            const a = createEl("a", "btn btn-ghost", `Abrir #${idx + 1}`);
            a.href = adj;
            a.target = "_blank";
            a.rel = "noopener noreferrer";
            links.append(previewBtn, a);
          } else if (adj) {
            links.append(createEl("span", "muted-text", String(adj)));
          }
        });
        if (links.children.length > 0) {
          card.append(links);
        }
      }
      thread.append(card);
    }
    msgSec.append(thread);
  }
  els.inspectorContent.append(msgSec);

  const canManageTicket = isAdmin() || Boolean(state.user?.id && assigneeId === state.user.id);
  const reviewSec = createEl("section", "inspector-section");
  reviewSec.append(createEl("h4", "section-title", "Responder y actualizar ticket"));

  if (!canManageTicket) {
    reviewSec.append(
      createEl("div", "muted-text", "Solo un administrador o el revisor asignado puede responder o actualizar este ticket.")
    );
    els.inspectorContent.append(reviewSec);
    return;
  }

  const stateField = createEl("label", "field");
  stateField.append(createEl("span", "", "Nuevo estado del ticket"));
  const stateSelect = document.createElement("select");
  const stateOptions = [
    { value: "en_proceso", label: "En proceso" },
    { value: "esperando_usuario", label: "Esperando usuario" },
    { value: "resuelto", label: "Resuelto" },
    { value: "cerrado", label: "Cerrado" }
  ];
  const currentState = (item.estado || "").toLowerCase();
  const initialState = stateOptions.some((opt) => opt.value === currentState) ? currentState : "en_proceso";
  for (const optCfg of stateOptions) {
    const opt = document.createElement("option");
    opt.value = optCfg.value;
    opt.textContent = optCfg.label;
    if (optCfg.value === initialState) {
      opt.selected = true;
    }
    stateSelect.append(opt);
  }
  stateField.append(stateSelect);
  reviewSec.append(stateField);

  const sp1 = document.createElement("div");
  sp1.style.height = "8px";
  reviewSec.append(sp1);

  const respField = createEl("label", "field");
  respField.append(createEl("span", "", "Respuesta publica al usuario (se muestra en la app)"));
  const respInput = document.createElement("textarea");
  respInput.rows = 3;
  respInput.placeholder = "Escribe una respuesta clara para el usuario...";
  respField.append(respInput);
  reviewSec.append(respField);

  const sp2 = document.createElement("div");
  sp2.style.height = "8px";
  reviewSec.append(sp2);

  const notaField = createEl("label", "field");
  notaField.append(createEl("span", "", "Nota interna (opcional, solo visible para el equipo)"));
  const notaInput = document.createElement("textarea");
  notaInput.rows = 2;
  notaInput.placeholder = "Anotacion interna de seguimiento o diagnostico...";
  notaField.append(notaInput);
  reviewSec.append(notaField);

  const btnRow = createEl("div", "decision-actions");
  const submitBtn = createEl("button", "btn btn-primary", "Guardar respuesta y estado");
  submitBtn.type = "button";
  submitBtn.disabled = state.busy;
  submitBtn.addEventListener("click", () =>
    submitTicketReview(item.id, stateSelect.value, respInput.value, notaInput.value)
  );
  btnRow.append(submitBtn);
  reviewSec.append(btnRow);
  els.inspectorContent.append(reviewSec);
}

function renderInspector() {
  if (state.activeTab === "team") return;
  const items = getFilteredItems();
  const item = items.find((i) => i.id === state.selectedId) || null;

  if (!item) {
    els.inspectorEmpty.hidden = false;
    els.inspectorContent.hidden = true;
    els.inspectorContent.replaceChildren();
    return;
  }

  els.inspectorEmpty.hidden = true;
  els.inspectorContent.hidden = false;
  els.inspectorContent.replaceChildren();

  if (state.activeTab === "reports") {
    renderReportInspector(item);
    return;
  }
  if (state.activeTab === "tickets") {
    renderTicketInspector(item);
    return;
  }

  const isDriver = state.activeTab === "driver";
  const sol = item.solicitante || {};
  const fullName = [sol.nombres, sol.apellidos].filter(Boolean).join(" ") || "Sin nombre";

  const headSec = createEl("section", "inspector-section");
  const headRow = createEl("div", "inspector-head");
  const headLeft = document.createElement("div");
  headLeft.append(
    createEl("h3", "", fullName),
    createEl("div", "muted-text", `${sol.correo || "-"} | ${sol.telefono || "Sin telefono"}`)
  );
  headRow.append(headLeft, createStatusPill(item.estado));
  headSec.append(headRow);
  els.inspectorContent.append(headSec);

  const applicantSec = createEl("section", "inspector-section");
  applicantSec.append(createEl("h4", "section-title", "Datos del solicitante"));
  const applicantGrid = createEl("div", "detail-grid");
  applicantGrid.append(
    buildDetailItem("ID de usuario", sol.usuario_id),
    buildDetailItem("Identidad verificada", sol.identidad_verificada ? "Si" : "No (pendiente de visto bueno)"),
    buildDetailItem("Revisor asignado", formatAssigneeLine(item.asignado_a)),
    buildDetailItem(isDriver ? "Fecha de postulacion" : "Fecha de envio DNI", formatDate(isDriver ? item.presentado_at : item.created_at))
  );
  applicantSec.append(applicantGrid);
  els.inspectorContent.append(applicantSec);

  const canReview = item.estado === "pendiente" || item.estado === "en_revision";
  const assignSec = buildAdminAssignSection(
    isDriver ? "driver" : "identity",
    item.id,
    item.asignado_a?.usuario_id || null,
    canReview
  );
  if (assignSec) els.inspectorContent.append(assignSec);

  if (isDriver) {
    const vSec = createEl("section", "inspector-section");
    vSec.append(createEl("h4", "section-title", "Vehiculo declarado"));
    if (item.vehiculo) {
      const vGrid = createEl("div", "detail-grid");
      vGrid.append(
        buildDetailItem("Placa", item.vehiculo.placa),
        buildDetailItem("Marca y modelo", `${item.vehiculo.marca} ${item.vehiculo.modelo}`),
        buildDetailItem("Anio", item.vehiculo.anio || "No especificado"),
        buildDetailItem("Color", item.vehiculo.color || "No especificado"),
        buildDetailItem("Capacidad de pasajeros", `${item.vehiculo.capacidad_pasajeros} plazas`),
        buildDetailItem("Estado del vehiculo", formatStatusLabel(item.vehiculo.estado))
      );
      vSec.append(vGrid);
    } else {
      vSec.append(createEl("div", "muted-text", "No se encontro registro de vehiculo."));
    }
    els.inspectorContent.append(vSec);

    const docsSec = createEl("section", "inspector-section");
    docsSec.append(createEl("h4", "section-title", "Documentos privados (Cloudflare R2)"));
    const cachedDocs = getCachedDocs("driver", item.id);
    const identDocs = Array.isArray(cachedDocs?.identidad_documentos)
      ? cachedDocs.identidad_documentos
      : (item.identidad?.documentos || []);
    const driverDocs = Array.isArray(cachedDocs?.documentos)
      ? cachedDocs.documentos
      : (item.documentos || []);
    const allDocs = [...identDocs, ...driverDocs];
    const hasLoadedDocs = Boolean(cachedDocs) || allDocs.some((d) => Boolean(d.url));

    if (item.identidad) {
      docsSec.append(
        createEl(
          "div",
          "muted-text",
          `DNI N.o ${item.identidad.numero_documento} (${formatStatusLabel(item.identidad.estado)})`
        ),
        createEl(
          "div",
          "muted-text",
          `Validacion RENIEC / Proveedor: ${item.identidad.referencia_proveedor || "Revision manual"}`
        )
      );
      const sp = document.createElement("div");
      sp.style.height = "8px";
      docsSec.append(sp);
    }
    if (allDocs.length === 0) {
      docsSec.append(createEl("div", "muted-text", "No hay documentos adjuntos."));
    } else if (!hasLoadedDocs) {
      const summaryTypes = allDocs
        .map((d) => `${formatDocType(d.tipo)} (${formatStatusLabel(d.estado || "vigente")})`)
        .join(", ");
      docsSec.append(
        buildOnDemandDocsBox(
          "driver",
          item.id,
          `${allDocs.length} documento(s) disponible(s): ${summaryTypes}.`,
          "Cargar documentos privados (R2)"
        )
      );
    } else {
      const docsGrid = createEl("div", "docs-grid");
      for (const doc of allDocs) {
        docsGrid.append(buildDocumentCard(doc));
      }
      docsSec.append(docsGrid);
    }
    els.inspectorContent.append(docsSec);
  } else {
    const idSec = createEl("section", "inspector-section");
    idSec.append(createEl("h4", "section-title", "Documentos de identidad (Cloudflare R2)"));
    const idGrid = createEl("div", "detail-grid");
    idGrid.append(
      buildDetailItem("Tipo", item.tipo_documento || "DNI"),
      buildDetailItem("Numero DNI", item.numero_documento || "-"),
      buildDetailItem("Validacion RENIEC / Proveedor", item.referencia_proveedor || "Revision manual")
    );
    idSec.append(idGrid);
    const sp = document.createElement("div");
    sp.style.height = "10px";
    idSec.append(sp);

    const cachedDocs = getCachedDocs("identity", item.id);
    const docs = Array.isArray(cachedDocs?.documentos)
      ? cachedDocs.documentos
      : (item.documentos || []);
    const hasLoadedDocs = Boolean(cachedDocs) || docs.some((d) => Boolean(d.url));

    if (docs.length === 0) {
      idSec.append(createEl("div", "muted-text", "Sin archivos adjuntos."));
    } else if (!hasLoadedDocs) {
      const summaryTypes = docs
        .map((d) => `${formatDocType(d.tipo)} (${formatStatusLabel(d.estado || "vigente")})`)
        .join(", ");
      idSec.append(
        buildOnDemandDocsBox(
          "identity",
          item.id,
          `${docs.length} documento(s) disponible(s): ${summaryTypes}.`,
          "Cargar documentos privados (R2)"
        )
      );
    } else {
      const docsGrid = createEl("div", "docs-grid");
      for (const doc of docs) {
        docsGrid.append(buildDocumentCard(doc));
      }
      idSec.append(docsGrid);
    }
    els.inspectorContent.append(idSec);
  }

  const decSec = createEl("section", "inspector-section");
  decSec.append(createEl("h4", "section-title", "Dictamen de revision"));

  if (!canReview) {
    const noteText = isDriver ? item.observaciones : item.motivo_rechazo;
    decSec.append(
      createEl(
        "div",
        "muted-text",
        `Esta solicitud ya fue dictaminada (${formatStatusLabel(item.estado)}).${noteText ? ` Observacion: ${noteText}` : ""}`
      )
    );
    els.inspectorContent.append(decSec);
    return;
  }

  let checklistBoxes = [];
  if (isDriver) {
    const checklist = createEl("div", "checklist");
    const checks = [
      "DNI legible y coincide con el nombre del solicitante",
      "Licencia de conducir vigente y sin restricciones",
      "SOAT vigente y Tarjeta de Propiedad corresponden a la placa declarada"
    ];
    checklistBoxes = checks.map((labelText) => {
      const row = createEl("label", "check-row");
      const cb = document.createElement("input");
      cb.type = "checkbox";
      row.append(cb, document.createTextNode(labelText));
      checklist.append(row);
      return cb;
    });
    decSec.append(checklist);
  }

  const obsField = createEl("label", "field");
  obsField.append(createEl("span", "", isDriver ? "Observaciones o motivo de rechazo" : "Motivo de rechazo (obligatorio si rechazas)"));
  const obsInput = document.createElement("textarea");
  obsInput.rows = 3;
  obsInput.placeholder = isDriver
    ? "Ej. Documentacion conforme / Falta SOAT vigente legible"
    : "Ej. Imagen borrosa del reverso del DNI";
  obsField.append(obsInput);
  decSec.append(obsField);

  const btnRow = createEl("div", "decision-actions");
  const approveBtn = createEl("button", "btn btn-approve", "Dar visto bueno (Aprobar)");
  approveBtn.type = "button";
  if (isDriver) {
    approveBtn.disabled = true;
    const syncApproveState = () => {
      approveBtn.disabled = state.busy || !checklistBoxes.every((cb) => cb.checked);
    };
    for (const cb of checklistBoxes) {
      cb.addEventListener("change", syncApproveState);
    }
  }

  const rejectBtn = createEl("button", "btn btn-reject", "Rechazar solicitud");
  rejectBtn.type = "button";

  approveBtn.addEventListener("click", () => submitDecision(item.id, "aprobado", obsInput.value));
  rejectBtn.addEventListener("click", () => submitDecision(item.id, "rechazado", obsInput.value));

  btnRow.append(approveBtn, rejectBtn);
  decSec.append(btnRow);
  els.inspectorContent.append(decSec);
}

function renderTeam() {
  if (state.activeTab !== "team" || els.teamPane.hidden || !isAdmin()) return;
  const list = state.reviewers || [];
  els.teamCount.textContent = String(list.length);
  els.teamTbody.replaceChildren();

  for (const rev of list) {
    const tr = document.createElement("tr");
    const tdName = document.createElement("td");
    tdName.append(
      createEl("div", "row-primary", `${rev.nombres} ${rev.apellidos}`),
      createEl("div", "row-secondary", rev.correo)
    );

    const tdRoles = document.createElement("td");
    const badges = createEl("div", "role-badges");
    for (const role of rev.roles || []) {
      badges.append(createEl("span", "role-tag", role));
    }
    tdRoles.append(badges);

    const tdAvail = document.createElement("td");
    tdAvail.append(
      createEl(
        "span",
        `availability-pill ${rev.disponible ? "disponible" : "pausa"}`,
        rev.disponible ? "Disponible" : "En pausa"
      )
    );

    const tdLoad = document.createElement("td");
    const ticketSuffix = rev.carga_tickets !== undefined ? ` | Tick: ${rev.carga_tickets}` : "";
    tdLoad.append(
      createEl("div", "row-primary", `${rev.carga_total} / ${rev.max_pendientes}`),
      createEl("div", "row-secondary", `Cond: ${rev.carga_conductor} | DNI: ${rev.carga_dni} | Recl: ${rev.carga_reportes}${ticketSuffix}`)
    );

    tr.append(tdName, tdRoles, tdAvail, tdLoad);
    els.teamTbody.append(tr);
  }
}

async function submitDecision(requestId, estado, noteRaw) {
  if (state.busy) return;
  const note = (noteRaw || "").trim();
  if (estado === "rechazado" && !note) {
    showFeedback("Ingresa el motivo u observacion antes de rechazar la solicitud.", "error");
    return;
  }
  state.busy = true;
  showFeedback("");
  try {
    if (state.activeTab === "driver") {
      await apiRequest(`/admin/driver/${encodeURIComponent(requestId)}/review`, {
        method: "POST",
        body: JSON.stringify({
          estado,
          observaciones: note
        })
      });
    } else {
      await apiRequest(`/admin/identity/${encodeURIComponent(requestId)}/review`, {
        method: "POST",
        body: JSON.stringify({
          estado,
          motivo_rechazo: note
        })
      });
    }
    showFeedback(
      estado === "aprobado"
        ? "Solicitud aprobada correctamente. Si habia casos en cola, el siguiente fue asignado."
        : "Solicitud rechazada y notificada en su estado.",
      "success"
    );
    state.docCache.delete(getDocCacheKey(state.activeTab === "driver" ? "driver" : "identity", requestId));
    await loadDashboardData();
  } catch (err) {
    showFeedback(err.message || "No se pudo registrar la decision.", "error");
  } finally {
    state.busy = false;
  }
}

async function submitReportDecision(reporteId, estado, conclusionRaw, notaRaw) {
  if (state.busy) return;
  const conclusion = (conclusionRaw || "").trim();
  const notaInterna = (notaRaw || "").trim();
  if ((estado === "resuelto" || estado === "archivado") && !conclusion) {
    showFeedback("La conclusion es obligatoria para resolver o archivar un reclamo.", "error");
    return;
  }
  state.busy = true;
  showFeedback("");
  try {
    await apiRequest(`/admin/reports/${encodeURIComponent(reporteId)}/review`, {
      method: "POST",
      body: JSON.stringify({
        estado,
        conclusion,
        nota_interna: notaInterna
      })
    });
    showFeedback(`Reclamo actualizado a estado "${formatStatusLabel(estado)}".`, "success");
    state.docCache.delete(getDocCacheKey("reports", reporteId));
    await loadDashboardData();
  } catch (err) {
    showFeedback(err.message || "No se pudo actualizar el reclamo.", "error");
  } finally {
    state.busy = false;
  }
}

async function submitTicketReview(ticketId, estado, respuestaRaw, notaRaw) {
  if (state.busy) return;
  const respuesta = (respuestaRaw || "").trim();
  const notaInterna = (notaRaw || "").trim();
  if (!respuesta && !notaInterna && !estado) {
    showFeedback("Indica un estado, respuesta publica o nota interna.", "error");
    return;
  }
  state.busy = true;
  showFeedback("");
  try {
    await apiRequest(`/admin/tickets/${encodeURIComponent(ticketId)}/review`, {
      method: "POST",
      body: JSON.stringify({
        estado,
        respuesta,
        nota_interna: notaInterna
      })
    });
    showFeedback(`Ticket actualizado a estado "${formatStatusLabel(estado)}".`, "success");
    state.docCache.delete(getDocCacheKey("tickets", ticketId));
    await loadDashboardData();
  } catch (err) {
    showFeedback(err.message || "No se pudo actualizar el ticket.", "error");
  } finally {
    state.busy = false;
  }
}

async function loadDashboardData() {
  if (!state.accessToken) return;
  if (state.loadController) {
    state.loadController.abort();
  }
  const controller = new AbortController();
  state.loadController = controller;
  const { signal } = controller;

  syncRoleControls();
  const scope = isAdmin() ? state.scopeFilter : "mine";
  const activeTab = state.activeTab;
  const reqOpts = { signal };

  const reqs = [
    apiRequest("/admin/summary", reqOpts),
    apiRequest("/admin/availability", reqOpts)
  ];

  let activeKind = null;
  if (activeTab === "driver" && canInspectIdentityAndDrivers()) {
    activeKind = "driver";
    reqs.push(
      apiRequest(
        `/admin/driver/requests?estado=${encodeURIComponent(state.statusFilter)}&scope=${encodeURIComponent(scope)}`,
        reqOpts
      )
    );
  } else if (activeTab === "identity" && canInspectIdentityAndDrivers()) {
    activeKind = "identity";
    reqs.push(
      apiRequest(
        `/admin/identity/requests?estado=${encodeURIComponent(state.statusFilter)}&scope=${encodeURIComponent(scope)}`,
        reqOpts
      )
    );
  } else if (activeTab === "reports") {
    activeKind = "reports";
    reqs.push(
      apiRequest(
        `/admin/reports?estado=${encodeURIComponent(reportsFilterQueryValue())}&scope=${encodeURIComponent(scope)}`,
        reqOpts
      )
    );
  } else if (activeTab === "tickets") {
    activeKind = "tickets";
    reqs.push(
      apiRequest(
        `/admin/tickets?estado=${encodeURIComponent(ticketsFilterQueryValue())}&scope=${encodeURIComponent(scope)}`,
        reqOpts
      )
    );
  }

  const loadRev = isAdmin() && (activeTab === "team" || state.reviewers.length === 0);
  if (loadRev) {
    reqs.push(apiRequest("/admin/reviewers", reqOpts));
  }

  try {
    const results = await Promise.all(reqs);
    if (signal.aborted || state.loadController !== controller) {
      return;
    }

    let idx = 0;
    state.summary = results[idx++];
    state.availability = results[idx++];

    if (activeKind === "driver") {
      const driverList = results[idx++];
      state.driverRequests = Array.isArray(driverList) ? driverList : [];
    } else if (activeKind === "identity") {
      const identityList = results[idx++];
      state.identityRequests = Array.isArray(identityList) ? identityList : [];
    } else if (activeKind === "reports") {
      const reportsList = results[idx++];
      state.reportRequests = Array.isArray(reportsList) ? reportsList : [];
    } else if (activeKind === "tickets") {
      const ticketsList = results[idx++];
      state.ticketRequests = Array.isArray(ticketsList) ? ticketsList : [];
    }

    if (!canInspectIdentityAndDrivers()) {
      state.driverRequests = [];
      state.identityRequests = [];
    }

    if (loadRev) {
      const revList = results[idx++];
      state.reviewers = Array.isArray(revList) ? revList : [];
    } else if (!isAdmin()) {
      state.reviewers = [];
    }

    renderSummary();
    renderQueue();
    renderInspector();
    renderTeam();
  } catch (err) {
    if (err?.name === "AbortError" || signal.aborted) {
      return;
    }
    throw err;
  } finally {
    if (state.loadController === controller) {
      state.loadController = null;
    }
  }
}

function applyDeepLinkFilters(deepLink) {
  if (!deepLink) return;
  if (deepLink.tab && ALLOWED_DEEP_LINK_TABS.has(deepLink.tab)) {
    state.activeTab = deepLink.tab;
  }
  if (deepLink.scope && ALLOWED_DEEP_LINK_SCOPES.has(deepLink.scope)) {
    state.scopeFilter = deepLink.scope;
  }
}

async function applyPendingDeepLink() {
  if (!state.pendingDeepLink) return;
  const { tab, id, retriedAllStatuses } = state.pendingDeepLink;
  state.pendingDeepLink = null;
  if (!id) return;
  if (tab && state.activeTab !== tab) return;

  const getActiveList = () => {
    if (state.activeTab === "driver") return state.driverRequests;
    if (state.activeTab === "identity") return state.identityRequests;
    if (state.activeTab === "reports") return state.reportRequests;
    if (state.activeTab === "tickets") return state.ticketRequests;
    return [];
  };

  let found = getActiveList().some((item) => item.id === id);
  if (!found && !retriedAllStatuses && state.statusFilter !== "todos") {
    state.statusFilter = "todos";
    for (const btn of els.filterButtons) {
      btn.classList.toggle("active", btn.dataset.status === "todos");
    }
    await loadDashboardData();
    found = getActiveList().some((item) => item.id === id);
  }

  if (found) {
    state.selectedId = id;
    renderQueue();
    renderInspector();
    const selectedRow = els.queueTbody.querySelector("tr.queue-row.selected");
    if (selectedRow) {
      selectedRow.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
  }
}

function openDocumentModal(doc) {
  if (!doc?.url) return;
  els.modalDocTitle.textContent = formatDocType(doc.tipo);
  els.modalDocMeta.textContent = `Estado: ${formatStatusLabel(doc.estado)} (URL temporal firmada de R2)`;
  els.modalDocExternal.href = doc.url;
  els.modalDocBody.replaceChildren();

  if (isPdfUrl(doc.url)) {
    const frame = document.createElement("iframe");
    frame.src = doc.url;
    frame.title = formatDocType(doc.tipo);
    els.modalDocBody.append(frame);
  } else {
    const img = document.createElement("img");
    img.src = doc.url;
    img.alt = formatDocType(doc.tipo);
    els.modalDocBody.append(img);
  }
  els.docModal.hidden = false;
}

function closeDocumentModal() {
  els.docModal.hidden = true;
  for (const el of els.modalDocBody.querySelectorAll("img, iframe")) {
    el.src = el.tagName === "IFRAME" ? "about:blank" : "";
  }
  els.modalDocBody.replaceChildren();
}

els.loginForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  setLoginError("");
  showFeedback("");
  const correo = els.loginEmail.value.trim();
  const password = els.loginPassword.value;
  els.loginSubmit.disabled = true;
  els.loginSubmit.textContent = "Verificando...";

  let loggedIn = false;
  try {
    const data = await apiRequest(
      "/auth/login",
      {
        method: "POST",
        body: JSON.stringify({ correo, password })
      },
      false
    );
    const roles = data?.roles || data?.user?.roles || [];
    if (!hasReviewerRole(roles)) {
      throw new Error("Acceso denegado: la cuenta no tiene rol admin, moderador ni soporte.");
    }
    state.accessToken = data.access_token;
    state.refreshToken = data.refresh_token;
    state.user = data.user || { correo };
    state.roles = roles;
    saveSession();
    if (isAdmin() && !state.pendingDeepLink?.scope) {
      state.scopeFilter = "all";
    }
    applyDeepLinkFilters(state.pendingDeepLink);
    renderAuthGate();
    loggedIn = true;
  } catch (err) {
    clearSession();
    renderAuthGate();
    setLoginError(err.message || "No se pudo iniciar sesion.");
  } finally {
    els.loginSubmit.disabled = false;
    els.loginSubmit.textContent = "Ingresar al panel";
  }

  if (loggedIn) {
    try {
      await loadDashboardData();
      await applyPendingDeepLink();
    } catch (err) {
      showFeedback(err.message || "Sesion iniciada, pero fallo la carga inicial del panel.", "error");
    }
  }
});

els.availabilityToggleBtn.addEventListener("click", async () => {
  if (state.busy) return;
  const current = Boolean(state.availability?.disponible);
  const next = !current;
  state.busy = true;
  els.availabilityToggleBtn.disabled = true;
  showFeedback("");
  try {
    const res = await apiRequest("/admin/availability", {
      method: "PATCH",
      body: JSON.stringify({ disponible: next })
    });
    const assigned = res?.asignadas_ahora;
    const totalNow =
      (assigned?.conductor || 0) +
      (assigned?.dni || 0) +
      (assigned?.reportes || 0) +
      (assigned?.tickets || 0);
    if (next && totalNow > 0) {
      const ticketMsg = assigned?.tickets ? `, ${assigned.tickets} ticket` : "";
      showFeedback(
        `Disponibilidad activada. Se asignaron automaticamente ${totalNow} solicitud(es) en cola (${assigned.conductor || 0} conductor, ${assigned.dni || 0} DNI, ${assigned.reportes || 0} reclamo${ticketMsg}).`,
        "success"
      );
    } else {
      showFeedback(next ? "Disponibilidad activada para recibir nuevas solicitudes." : "Cola en pausa. No recibiras nuevas asignaciones automaticas.", "success");
    }
    state.docCache.clear();
    await loadDashboardData();
  } catch (err) {
    showFeedback(err.message || "No se pudo cambiar tu disponibilidad.", "error");
  } finally {
    state.busy = false;
    renderAvailability();
  }
});

els.createReviewerForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  if (state.busy) return;
  const checkedRoles = Array.from(document.querySelectorAll('input[name="rev-role"]:checked')).map((el) => el.value);
  if (checkedRoles.length === 0) {
    showFeedback("Selecciona al menos un rol interno para el revisor.", "error");
    return;
  }
  const maxVal = Number(els.revMax.value || "10");
  state.busy = true;
  els.createReviewerBtn.disabled = true;
  showFeedback("");
  try {
    await apiRequest("/admin/reviewers", {
      method: "POST",
      body: JSON.stringify({
        nombres: els.revNombres.value.trim(),
        apellidos: els.revApellidos.value.trim(),
        correo: els.revCorreo.value.trim(),
        telefono: els.revTelefono.value.trim(),
        password: els.revPassword.value,
        roles: checkedRoles,
        max_pendientes: Number.isFinite(maxVal) ? maxVal : 10
      })
    });
    els.createReviewerForm.reset();
    els.revMax.value = "10";
    showFeedback("Empleado revisor registrado y activado en la cola de asignaciones.", "success");
    await loadDashboardData();
  } catch (err) {
    showFeedback(err.message || "No se pudo registrar al empleado.", "error");
  } finally {
    state.busy = false;
    els.createReviewerBtn.disabled = false;
  }
});

els.refreshBtn.addEventListener("click", async () => {
  showFeedback("");
  try {
    await loadDashboardData();
  } catch (err) {
    showFeedback(err.message || "Error al actualizar datos.", "error");
  }
});

els.logoutBtn.addEventListener("click", async () => {
  try {
    await apiRequest("/auth/logout", { method: "POST" }, false);
  } catch {
    // Ignorar error de logout en red al limpiar sesion local.
  }
  clearSession();
  renderAuthGate();
});

for (const btn of els.tabButtons) {
  btn.addEventListener("click", async () => {
    const nextTab = btn.dataset.tab;
    if (nextTab === state.activeTab) return;
    state.activeTab = nextTab;
    state.selectedId = null;
    syncRoleControls();
    renderQueue();
    renderInspector();
    renderTeam();
    try {
      await loadDashboardData();
    } catch (err) {
      showFeedback(err.message || "Error al cargar pestana.", "error");
    }
  });
}

for (const btn of els.scopeButtons) {
  btn.addEventListener("click", async () => {
    state.scopeFilter = btn.dataset.scope;
    state.selectedId = null;
    clearOtherTabQueues(state.activeTab);
    syncRoleControls();
    renderInspector();
    try {
      await loadDashboardData();
    } catch (err) {
      showFeedback(err.message || "Error al cambiar alcance.", "error");
    }
  });
}

for (const btn of els.filterButtons) {
  btn.addEventListener("click", async () => {
    state.statusFilter = btn.dataset.status;
    state.selectedId = null;
    clearOtherTabQueues(state.activeTab);
    for (const other of els.filterButtons) {
      other.classList.toggle("active", other === btn);
    }
    renderInspector();
    try {
      await loadDashboardData();
    } catch (err) {
      showFeedback(err.message || "Error al filtrar solicitudes.", "error");
    }
  });
}

els.searchInput.addEventListener("input", () => {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer);
  }
  const value = els.searchInput.value;
  searchDebounceTimer = setTimeout(() => {
    searchDebounceTimer = null;
    state.searchQuery = value;
    renderQueue();
    renderInspector();
  }, 180);
});

els.modalCloseBtn.addEventListener("click", closeDocumentModal);
els.docModal.addEventListener("click", (e) => {
  if (e.target === els.docModal) {
    closeDocumentModal();
  }
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && !els.docModal.hidden) {
    closeDocumentModal();
  }
});

(async function bootstrap() {
  const params = new URLSearchParams(window.location.search);
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw) {
      const saved = JSON.parse(raw);
      const hadLegacyApiBase = Object.prototype.hasOwnProperty.call(saved, "apiBase");
      state.accessToken = saved.accessToken || "";
      state.refreshToken = saved.refreshToken || "";
      state.user = saved.user || null;
      state.roles = saved.roles || [];
      if (hadLegacyApiBase) {
        if (state.accessToken) {
          saveSession();
        } else {
          localStorage.removeItem(STORAGE_KEY);
        }
      }
    }
  } catch {
    clearSession();
  }
  const deepTab = (params.get("tab") || "").trim();
  const deepId = (params.get("id") || "").trim();
  const deepScope = (params.get("scope") || "").trim();
  const validTab = ALLOWED_DEEP_LINK_TABS.has(deepTab) ? deepTab : "";
  const validScope = ALLOWED_DEEP_LINK_SCOPES.has(deepScope) ? deepScope : "";
  if (validTab || deepId) {
    state.pendingDeepLink = {
      tab: validTab,
      id: deepId,
      scope: validScope,
      retriedAllStatuses: false
    };
    applyDeepLinkFilters(state.pendingDeepLink);
  }
  if (state.accessToken && hasReviewerRole(state.roles) && isAdmin() && !state.pendingDeepLink?.scope) {
    state.scopeFilter = "all";
  }
  renderAuthGate();
  if (state.accessToken && hasReviewerRole(state.roles)) {
    try {
      await loadDashboardData();
      await applyPendingDeepLink();
    } catch (err) {
      showFeedback(err.message || "No se pudo cargar el expediente inicial.", "error");
    }
  }
})();
