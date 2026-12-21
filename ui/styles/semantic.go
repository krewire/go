package styles

import "strings"

// SemanticRule holds pre-designed semantic component definitions for the Code Garden aesthetic.
type SemanticComponent struct {
	Name    string
	Trigger string // class trigger, e.g. "btn"
	CSS     string
}

// SemanticComponents returns all semantic components in KrewireCSS.
var SemanticComponents = []SemanticComponent{
	{
		Name:    "Badge",
		Trigger: "badge",
		CSS: `.badge {
  display: inline-flex;
  align-items: center;
  gap: 0.375rem;
  border-radius: 9999px;
  padding: 0.22rem 0.7rem;
  font-family: var(--ui-font-sans);
  font-size: var(--ui-text-xs);
  line-height: var(--ui-leading-snug);
  font-weight: 500;
  letter-spacing: 0.01em;
  border: 1px solid transparent;
  box-shadow: none;
  white-space: nowrap;
}
.badge-primary {
  background-color: var(--primary-subtle);
  color: var(--primary);
  border-color: rgba(57, 211, 83, 0.3);
}
.badge-secondary {
  background-color: var(--secondary-subtle);
  color: var(--secondary);
  border-color: rgba(0, 209, 193, 0.3);
}
.badge-accent {
  background-color: var(--accent-subtle);
  color: var(--accent);
  border-color: rgba(255, 59, 46, 0.3);
}
.badge-muted {
  background-color: var(--bg-2);
  color: var(--fg-muted);
}
.badge-green {
  background-color: rgba(57, 211, 83, 0.14);
  border-color: rgba(57, 211, 83, 0.3);
  color: var(--primary, #39D353);
}
.badge-cyan {
  background-color: rgba(0, 209, 193, 0.14);
  border-color: rgba(0, 209, 193, 0.3);
  color: var(--secondary, #00D1C1);
}
.badge-yellow {
  background-color: rgba(245, 158, 11, 0.12);
  border-color: rgba(245, 158, 11, 0.3);
  color: var(--accent, #f59e0b);
}
.badge-red {
  background-color: rgba(255, 59, 46, 0.14);
  border-color: rgba(255, 59, 46, 0.3);
  color: var(--error, #FF3B2E);
}
.badge-purple {
  background-color: rgba(139, 92, 246, 0.12);
  border-color: rgba(139, 92, 246, 0.3);
  color: #8b5cf6;
}
.badge-gray {
  background-color: var(--bg-2);
  border-color: var(--border);
  color: var(--fg-muted);
}
.badge-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  box-shadow: 0 0 8px currentColor;
  animation: kui-pulse-ring 2.4s infinite;
  display: inline-block;
}`,
	},
	{
		Name:    "Card",
		Trigger: "card",
		CSS: `.card {
  display: flex;
  width: 100%;
  min-width: 0;
  flex-direction: column;
  border-radius: var(--ui-radius-lg, 14px);
  background-color: var(--surface);
  padding: 1.5rem;
  border: 1px solid var(--border-subtle, var(--border));
  box-shadow: var(--ui-shadow-sm);
  transition: transform var(--ui-duration-fast) var(--ui-ease-standard), box-shadow var(--ui-duration-fast) var(--ui-ease-standard), border-color var(--ui-duration-fast) var(--ui-ease-standard);
  box-sizing: border-box;
}
.card:hover {
  transform: translateY(-1px);
  box-shadow: var(--ui-shadow-md);
  border-color: color-mix(in srgb, var(--primary) 35%, var(--border));
}
.card-clickable {
  text-decoration: none;
  color: inherit;
  cursor: pointer;
}
.card-featured {
  background: var(--bg-2);
  border-color: var(--primary);
  box-shadow: var(--ui-shadow);
}
.card-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 1rem;
}
.card-titles {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  flex: 1;
}
.card-title {
  margin: 0;
  font-size: 1.15rem;
  font-weight: 700;
  letter-spacing: -0.01em;
  color: inherit;
}
.card-subtitle {
  margin: 0;
  font-size: 0.85rem;
  color: var(--fg-muted);
  font-weight: 400;
}
.card-badge {
  font-size: 0.75rem;
  font-weight: 600;
  padding: 0.2rem 0.55rem;
}
.card-header {
  font-weight: 700;
  font-size: 1.15rem;
  margin-bottom: 1rem;
  display: flex;
  justify-content: space-between;
  align-items: center;
  border-bottom: 1px solid var(--border);
  padding-bottom: 0.5rem;
}`,
	},
	{
		Name:    "Button",
		Trigger: "btn",
		CSS: `.btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 0.5rem;
  font-family: inherit;
  font-weight: 600;
  border-radius: var(--radius, 10px);
  border: 1px solid var(--border-subtle, var(--border));
  box-shadow: none;
  cursor: pointer;
  text-decoration: none;
  transition: transform 0.15s var(--ui-ease-standard), box-shadow 0.15s var(--ui-ease-standard), background-color 0.15s ease, border-color 0.15s ease;
  line-height: 1.25;
  white-space: nowrap;
  box-sizing: border-box;
}
.btn:hover:not(:disabled):not([aria-disabled="true"]) {
  transform: translateY(-1px);
  box-shadow: var(--ui-shadow-sm);
}
.btn:active:not(:disabled):not([aria-disabled="true"]) {
  transform: translateY(0px);
  box-shadow: var(--ui-shadow-sm);
}
.btn:disabled, .btn[aria-disabled="true"] {
  opacity: 0.5;
  cursor: not-allowed;
  transform: none;
  box-shadow: none;
}
.btn-xs { padding: 0.25rem 0.5rem; font-size: 0.75rem; border-radius: var(--radius-sm, 6px); }
.btn-sm { padding: 0.375rem 0.75rem; font-size: 0.8125rem; border-radius: var(--radius-sm, 6px); }
.btn-md { padding: 0.5rem 1rem; font-size: 0.875rem; border-radius: var(--radius, 8px); }
.btn-lg { padding: 0.625rem 1.25rem; font-size: 1rem; border-radius: var(--radius-lg, 12px); }

.btn-primary, button.btn-primary, a.btn-primary {
  background: linear-gradient(135deg, var(--primary, #39D353), color-mix(in srgb, var(--primary, #39D353) 65%, var(--secondary, #00D1C1)));
  color: var(--primary-content, #0B1F3B) !important;
  border-color: color-mix(in srgb, var(--primary, #39D353) 75%, var(--secondary, #00D1C1));
  box-shadow: 0 6px 20px rgba(57, 211, 83, 0.24);
}
.btn-primary:hover:not(:disabled):not([aria-disabled="true"]),
button.btn-primary:hover:not(:disabled):not([aria-disabled="true"]),
a.btn-primary:hover:not(:disabled):not([aria-disabled="true"]) {
  background: linear-gradient(135deg, var(--primary-hover, #2ecc50), var(--secondary, #00D1C1));
  border-color: var(--secondary, #00D1C1);
  box-shadow: 0 10px 28px rgba(0, 209, 193, 0.3);
  color: var(--primary-content, #0B1F3B) !important;
}

.btn-secondary, button.btn-secondary, a.btn-secondary {
  background: var(--secondary, #00D1C1);
  color: var(--secondary-content, #0B1F3B) !important;
  border-color: var(--secondary, #00D1C1);
}
.btn-secondary:hover:not(:disabled):not([aria-disabled="true"]),
button.btn-secondary:hover:not(:disabled):not([aria-disabled="true"]),
a.btn-secondary:hover:not(:disabled):not([aria-disabled="true"]) {
  background: var(--secondary-hover, #00b8aa);
  border-color: var(--secondary-hover, #00b8aa);
  color: var(--secondary-content, #0B1F3B) !important;
}

.btn-accent, .btn-danger, .btn-error,
button.btn-accent, button.btn-danger, button.btn-error,
a.btn-accent, a.btn-danger, a.btn-error {
  background: var(--accent, #FF3B2E);
  color: #ffffff !important;
  border-color: var(--accent, #FF3B2E);
}
.btn-accent:hover:not(:disabled):not([aria-disabled="true"]),
button.btn-accent:hover:not(:disabled):not([aria-disabled="true"]),
a.btn-accent:hover:not(:disabled):not([aria-disabled="true"]) {
  background: var(--accent-hover, #e0281b);
  border-color: var(--accent-hover, #e0281b);
  color: #ffffff !important;
}

.btn-outline, button.btn-outline, a.btn-outline {
  background: transparent;
  color: var(--fg, #0B1F3B) !important;
  border-color: var(--border, #e2ded4);
}
.btn-outline:hover:not(:disabled):not([aria-disabled="true"]),
button.btn-outline:hover:not(:disabled):not([aria-disabled="true"]),
a.btn-outline:hover:not(:disabled):not([aria-disabled="true"]) {
  background: var(--bg-2, #F2EDE4);
  color: var(--fg, #0B1F3B) !important;
}

.btn-ghost, button.btn-ghost, a.btn-ghost {
  background: transparent;
  border-color: transparent;
  box-shadow: none;
  color: var(--fg, #0B1F3B) !important;
}
.btn-ghost:hover:not(:disabled):not([aria-disabled="true"]),
button.btn-ghost:hover:not(:disabled):not([aria-disabled="true"]),
a.btn-ghost:hover:not(:disabled):not([aria-disabled="true"]) {
  background: var(--bg-2, #f5f5f4);
  color: var(--fg, #1c1917) !important;
  transform: none;
  box-shadow: none;
}

.btn-logout {
  background: var(--surface, #ffffff);
  border: 1px solid var(--border, #e7e5e4);
  font-weight: 600;
  padding: 0.35rem 0.75rem;
  border-radius: var(--radius-sm, 6px);
  cursor: pointer;
  box-shadow: var(--ui-shadow-sm);
  font-family: inherit;
  color: var(--fg, #1c1917);
  transition: all 0.15s ease;
}
.btn-logout:hover {
  background: var(--error, #FF3B2E);
  border-color: var(--error, #FF3B2E);
  color: #ffffff;
}

.btn-sso {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 0.625rem;
  width: 100%;
  padding: 0.75rem 1.25rem;
  background-color: var(--primary, #39D353);
  color: var(--primary-content, #0B1F3B);
  font-family: inherit;
  font-size: 0.95rem;
  font-weight: 600;
  text-decoration: none;
  border: 1px solid var(--primary, #39D353);
  border-radius: var(--radius, 8px);
  box-shadow: var(--ui-shadow-sm);
  cursor: pointer;
  transition: transform 0.15s ease, box-shadow 0.15s ease, background-color 0.15s ease;
  box-sizing: border-box;
}
.btn-sso:hover {
  background-color: var(--primary-hover, #2ecc50);
  transform: translateY(-1px);
  box-shadow: var(--ui-shadow);
  color: var(--primary-content, #0B1F3B);
  text-decoration: none;
}
.btn-sso:active {
  transform: translateY(0px);
  box-shadow: var(--ui-shadow-sm);
}`,
	},
	{
		Name:    "Alert",
		Trigger: "alert",
		CSS: `.alert, .alert-banner {
  display: flex;
  align-items: flex-start;
  gap: 0.75rem;
  padding: 0.9rem 1.2rem;
  border-radius: var(--radius-md, 10px);
  border: 1px solid var(--border-glass, var(--border));
  border-left: 3px solid var(--secondary, #00D1C1);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
  box-shadow: var(--ui-shadow-sm);
  margin: 1rem 0;
  font-size: 0.875rem;
  line-height: 1.5;
  box-sizing: border-box;
}
.alert-icon {
  width: 20px;
  height: 20px;
  font-size: 1.1rem;
  font-weight: 700;
  line-height: 1.2;
  flex-shrink: 0;
}
.alert-content {
  flex: 1;
  min-width: 0;
}
.alert-title {
  display: block;
  font-size: 0.9rem;
  font-weight: 600;
  margin-bottom: 0.2rem;
}
.alert-message {
  font-size: 0.85rem;
}
.alert-close {
  background: transparent;
  border: 1px solid var(--border, #e7e5e4);
  border-radius: 6px;
  cursor: pointer;
  font-size: 1.1rem;
  line-height: 1;
  padding: 0.15rem 0.4rem;
  color: var(--fg, #1c1917);
}
.alert-info {
  background: rgba(0, 209, 193, 0.08);
  border-color: rgba(0, 209, 193, 0.25);
  border-left-color: var(--secondary, #00D1C1);
  color: var(--fg, #0B1F3B);
}
.alert-success {
  background: rgba(57, 211, 83, 0.09);
  border-color: rgba(57, 211, 83, 0.26);
  border-left-color: var(--primary, #39D353);
  color: var(--fg, #0B1F3B);
}
.alert-warning {
  background: rgba(245, 158, 11, 0.09);
  border-color: rgba(245, 158, 11, 0.26);
  border-left-color: var(--warning, #f59e0b);
  color: var(--fg, #0B1F3B);
}
.alert-error, .alert-danger {
  background-color: rgba(255, 59, 46, 0.09);
  border-color: rgba(255, 59, 46, 0.28);
  border-left-color: var(--accent, #FF3B2E);
  color: var(--accent, #FF3B2E);
  box-shadow: var(--ui-shadow-sm);
}
.alert-error .alert-icon, .alert-danger .alert-icon {
  color: #ef4444;
}`,
	},
	{
		Name:    "Table",
		Trigger: "table",
		CSS: `.table-wrapper, .kiw-table-wrapper {
  width: 100%;
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
  border-radius: var(--radius-lg, 12px);
  border: 1px solid var(--border, #e7e5e4);
  box-sizing: border-box;
  margin-bottom: 1rem;
}
table.modern-table, table.kiw-table, table.table, table.brutalist-table {
  width: 100%;
  border-collapse: collapse;
  text-align: left;
  font-size: 0.875rem;
  color: var(--fg, #1c1917);
  background: var(--surface, #ffffff);
}
table.modern-table th, table.kiw-table th, table.table th, table.brutalist-table th {
  background: var(--bg-2, #f5f5f4);
  color: var(--fg-muted, #78716c);
  border-bottom: 1px solid var(--border, #e7e5e4);
  padding: 0.75rem 1rem;
  font-weight: 600;
  font-size: 0.75rem;
  letter-spacing: 0.03em;
  white-space: nowrap;
}
table.modern-table td, table.kiw-table td, table.table td, table.brutalist-table td {
  border-bottom: 1px solid var(--border, #e7e5e4);
  padding: 0.75rem 1rem;
  vertical-align: middle;
}
table.modern-table tr:last-child td,
table.kiw-table tr:last-child td,
table.table tr:last-child td,
table.brutalist-table tr:last-child td {
  border-bottom: none;
}
table.modern-table tr:hover td,
table.kiw-table tr:hover td,
table.table tr:hover td,
table.brutalist-table tr:hover td {
  background-color: rgba(16, 185, 129, 0.04);
}`,
	},
	{
		Name:    "Form",
		Trigger: "form",
		CSS: `.form-group, .field-group {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
  margin-bottom: 1.25rem;
  box-sizing: border-box;
}
label.form-label, .field-label {
  display: block;
  font-weight: 600;
  font-size: 0.875rem;
  margin-bottom: 0.25rem;
  letter-spacing: normal;
  color: var(--fg, #1c1917);
}
.field-required {
  color: var(--error, #ef4444);
  font-weight: 700;
  margin-left: 0.2rem;
}
input.form-input, .field-input,
select.form-select, .field-select,
textarea.form-textarea, .field-textarea {
  width: 100%;
  padding: 0.55rem 0.875rem;
  font-size: 0.875rem;
  font-family: inherit;
  border-radius: var(--radius, 8px);
  border: 1px solid var(--border, #e2ded4);
  background: var(--surface, #ffffff);
  color: var(--fg, #0B1F3B);
  box-shadow: var(--ui-shadow-sm);
  outline: none;
  box-sizing: border-box;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}
input.form-input:focus, .field-input:focus,
select.form-select:focus, textarea.form-textarea:focus {
  border-color: var(--secondary, #00D1C1);
  box-shadow: 0 0 0 3px rgba(0, 209, 193, 0.18), 0 0 14px rgba(57, 211, 83, 0.12);
}
.field-input.has-error, input.form-input.has-error {
  border-color: var(--error, #FF3B2E);
}
.form-hint, .field-help {
  font-size: 0.78rem;
  color: var(--fg-muted, #57677d);
  margin-top: 0.25rem;
}
.form-error, .field-error {
  font-size: 0.78rem;
  font-weight: 600;
  color: var(--error, #FF3B2E);
  margin-top: 0.25rem;
}`,
	},
	{
		Name:    "AppShell",
		Trigger: "top-bar",
		CSS: `header.top-bar, .top-bar {
  background-color: var(--surface, #ffffff);
  border: none;
  border-bottom: 1px solid var(--border, #e7e5e4);
  box-shadow: var(--ui-shadow-sm);
  padding: 0.875rem 1.5rem;
  display: flex;
  justify-content: space-between;
  align-items: center;
  position: sticky;
  top: 0;
  z-index: var(--ui-z-sticky, 100);
  box-sizing: border-box;
}
.brand-icon-box {
  display: inline-grid;
  place-items: center;
  width: 32px;
  height: 32px;
  background: var(--primary, #39D353);
  border: 1px solid var(--primary, #39D353);
  border-radius: var(--radius-sm, 6px);
  box-shadow: var(--ui-shadow-sm);
  color: var(--primary-content, #0B1F3B);
  flex-shrink: 0;
}
.brand-badge {
  background: rgba(0, 209, 193, 0.1);
  border: 1px solid rgba(0, 209, 193, 0.3);
  border-radius: 9999px;
  padding: 0.15rem 0.55rem;
  font-size: 0.72rem;
  font-family: var(--ui-font-mono);
  font-weight: 600;
  box-shadow: none;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  color: var(--secondary, #0d9488);
}
.metric-card {
  background: var(--surface, #ffffff);
  border: 1px solid var(--border, #e7e5e4);
  border-radius: var(--radius-lg, 12px);
  box-shadow: var(--ui-shadow-sm);
  padding: 1.25rem;
  position: relative;
  transition: transform 0.15s ease, box-shadow 0.15s ease, border-color 0.15s ease;
  box-sizing: border-box;
}
.metric-card:hover {
  transform: translateY(-2px);
  box-shadow: var(--ui-shadow-md);
  border-color: var(--border-focus);
}`,
	},
	{
		Name:    "Navbar",
		Trigger: "navbar",
		CSS: `.navbar,
header.navbar {
  position: sticky;
  top: 0;
  z-index: 50;
  width: 100%;
  border: none !important;
  border-top: none !important;
  border-left: none !important;
  border-right: none !important;
  border-bottom: 1px solid var(--border-subtle, var(--border)) !important;
  background-color: color-mix(in srgb, var(--bg) 82%, transparent) !important;
  backdrop-filter: blur(14px) saturate(160%);
  -webkit-backdrop-filter: blur(14px) saturate(160%);
  box-shadow: none !important;
  box-sizing: border-box;
}
:root[data-theme="dark"] .navbar,
html[data-theme="dark"] .navbar,
.dark .navbar {
  border-bottom: 1px solid var(--border-subtle, var(--border)) !important;
  background-color: color-mix(in srgb, var(--bg) 82%, transparent) !important;
}
.navbar .container-site {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: nowrap;
  gap: 0.75rem;
  padding-top: 0.875rem !important;
  padding-bottom: 0.875rem !important;
}
.navbar-brand-slot {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  min-width: 0;
  flex-shrink: 0;
}
.navbar-actions {
  display: flex;
  align-items: center;
  flex-wrap: nowrap;
  gap: 0.5rem;
  flex-shrink: 0;
}
.navbar-github {
  display: none !important;
}
.navbar-hamburger {
  display: inline-flex;
  flex-shrink: 0;
}
.nav-menu {
  display: none;
}
@media (min-width: 1024px) {
  .nav-menu,
  div.nav-menu,
  nav.nav-menu,
  .navbar .nav-menu {
    display: flex !important;
    align-items: center;
    flex-wrap: nowrap;
    gap: 0.25rem;
    margin-left: auto;
    margin-right: 0.5rem;
    white-space: nowrap;
  }
  .navbar .nav-menu a {
    white-space: nowrap;
    flex-shrink: 0;
  }
  .navbar-hamburger {
    display: none !important;
  }
  .navbar-github {
    display: inline-flex !important;
  }
}`,
	},
	{
		Name:    "Drawer",
		Trigger: "drawer",
		CSS: `.drawer {
  position: fixed;
  z-index: 1000;
  display: flex;
  flex-direction: column;
  background: var(--surface, #ffffff);
  color: var(--fg);
  box-sizing: border-box;
  visibility: hidden;
  pointer-events: none;
  transition: transform 0.25s cubic-bezier(0.16, 1, 0.3, 1), visibility 0.25s ease;
}
.drawer.drawer-right {
  top: 0;
  right: 0;
  bottom: 0;
  width: min(85vw, 22rem);
  max-width: 100vw;
  height: 100vh;
  border-left: 1px solid var(--border-subtle, var(--border));
  box-shadow: var(--ui-shadow-xl, 0 20px 40px -8px rgba(11, 31, 59, 0.12));
  transform: translateX(100%);
}
.drawer.drawer-left {
  top: 0;
  left: 0;
  bottom: 0;
  width: min(85vw, 22rem);
  max-width: 100vw;
  height: 100vh;
  border-right: 1px solid var(--border-subtle, var(--border));
  box-shadow: var(--ui-shadow-xl, 0 20px 40px -8px rgba(11, 31, 59, 0.12));
  transform: translateX(-100%);
}
.drawer.drawer-open {
  visibility: visible !important;
  pointer-events: auto !important;
  transform: translateX(0) !important;
}
.drawer-panel {
  display: flex;
  flex-direction: column;
  height: 100%;
  width: 100%;
  overflow: hidden;
}
.drawer-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 1rem 1.25rem;
  border-bottom: 1px solid var(--border-subtle, var(--border));
  flex-shrink: 0;
}
.drawer-title {
  margin: 0;
  font-size: 1rem;
  font-weight: 700;
  color: var(--fg);
}
.drawer-close {
  background: transparent;
  border: 1px solid var(--border-subtle, var(--border));
  border-radius: var(--ui-radius-sm, 6px);
  width: 2rem;
  height: 2rem;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  color: var(--fg);
}
.drawer-close:hover {
  background: var(--bg-2);
}
.drawer-body {
  flex: 1 1 auto;
  overflow-y: auto;
  padding: 1rem 1.25rem;
}
.mobile-nav-items {
  display: flex;
  flex-direction: column;
  gap: 0.375rem;
}
.drawer-backdrop {
  position: fixed;
  inset: 0;
  z-index: 999;
  background: rgba(11, 31, 59, 0.4);
  backdrop-filter: blur(4px);
  opacity: 0;
  visibility: hidden;
  pointer-events: none;
  transition: opacity 0.2s ease, visibility 0.2s ease;
}
.drawer-backdrop.drawer-open {
  opacity: 1;
  visibility: visible;
  pointer-events: auto;
}
:root[data-theme="dark"] .drawer,
html[data-theme="dark"] .drawer,
.dark .drawer {
  background: var(--surface, #0f284a);
}`,
	},
	{
		Name:    "Brand",
		Trigger: "brand",
		CSS: `.brand {
  display: inline-flex;
  align-items: center;
  gap: 0.5rem;
  font-weight: 800;
  letter-spacing: -0.025em;
  color: var(--fg);
  text-decoration: none;
  flex-shrink: 0;
}
.brand:hover {
  text-decoration: none;
  color: var(--fg);
}
.brand-icon {
  width: 2rem;
  height: 2rem;
  padding: 0.375rem;
  border-radius: var(--ui-radius, 10px);
  background-color: var(--primary);
  color: var(--primary-content);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}
.brand-icon svg {
  width: 100%;
  height: 100%;
  display: block;
}
.brand-name {
  font-size: 1rem;
  font-weight: 800;
  letter-spacing: -0.025em;
}`,
	},
	{
		Name:    "CodeInline",
		Trigger: "code-inline",
		CSS: `.code-inline {
  border-radius: var(--ui-radius-xs, 4px);
  padding: 0.125rem 0.375rem;
  font-family: var(--ui-font-mono);
  font-size: var(--ui-text-xs);
  font-weight: var(--ui-font-bold);
  background-color: var(--bg-2);
  color: var(--fg);
  border: 1px solid var(--border);
  line-height: var(--ui-leading-normal);
}`,
	},
	{
		Name:    "ThemeSwitch",
		Trigger: "theme-switch",
		CSS: `.theme-switch .sun-icon { display: var(--show-sun, inline); }
.theme-switch .moon-icon { display: var(--show-moon, none); }
html[data-theme="dark"] .theme-switch .sun-icon,
.dark .theme-switch .sun-icon {
  display: none !important;
}
html[data-theme="dark"] .theme-switch .moon-icon,
.dark .theme-switch .moon-icon {
  display: inline !important;
}`,
	},
	{
		Name:    "AppLayout",
		Trigger: "app-shell",
		CSS: `.app-shell {
  display: flex;
  flex: 1 1 auto;
  min-height: 0;
  width: 100%;
}
.app-sidebar-wrap {
  width: 16.5rem;
  flex-shrink: 0;
  border-right: 1px solid var(--border);
  background: var(--bg-2);
  transition: width 0.2s cubic-bezier(0.16, 1, 0.3, 1);
  overflow: hidden;
}
html.sidebar-collapsed .app-sidebar-wrap {
  width: 0;
  border-right: 0;
}
.app-sidebar {
  width: 16.5rem;
  padding: 1.25rem 1rem;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: 1.5rem;
  height: 100%;
  box-sizing: border-box;
}
.sidebar-heading {
  padding: 0 0.5rem;
  margin-bottom: 0.25rem;
  font-size: 0.7rem;
  font-weight: 800;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  color: var(--fg-muted);
}
.sidebar-link {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0.5rem 0.75rem;
  border-radius: var(--radius, 0.625rem);
  font-size: 0.875rem;
  font-weight: 500;
  color: var(--fg);
  text-decoration: none;
  transition: background 0.15s ease, color 0.15s ease;
}
.sidebar-link:hover {
  background: var(--bg);
  color: var(--primary);
  text-decoration: none;
}
.sidebar-link.is-active {
  background: linear-gradient(90deg, color-mix(in srgb, var(--primary) 16%, transparent), color-mix(in srgb, var(--secondary) 8%, transparent));
  border-left: 2px solid var(--primary);
  color: var(--primary);
  font-weight: 700;
}
.app-sidebar-close { display: none; }
.sidebar-overlay { display: none; }
@media (max-width: 63.99rem) {
  .app-sidebar-wrap { width: 0; border-right: 0; }
  .app-sidebar {
    position: fixed;
    top: 0;
    left: 0;
    bottom: 0;
    width: min(82vw, 18.5rem);
    z-index: 60;
    background: var(--bg-2);
    border-right: 1px solid var(--border);
    box-shadow: 4px 0 24px rgba(0, 0, 0, 0.18);
    transform: translateX(-100%);
    transition: transform 0.2s cubic-bezier(0.16, 1, 0.3, 1);
    overflow-y: auto;
  }
  html.sidebar-open .app-sidebar { transform: translateX(0); }
  html.sidebar-open .sidebar-overlay {
    display: block;
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.45);
    z-index: 55;
  }
  .app-sidebar-close { display: inline-flex; }
}
.app-main {
  flex: 1 1 auto;
  min-width: 0;
  padding: 1.75rem 2rem;
  box-sizing: border-box;
}
.nav-link {
  font-size: 0.875rem;
  font-weight: 600;
  color: var(--fg);
  padding: 0.375rem 0.75rem;
  border-radius: var(--radius-sm, 0.375rem);
  text-decoration: none;
  transition: background 0.15s ease, color 0.15s ease;
}
.nav-link:hover {
  background: var(--bg-2);
  color: var(--primary);
  text-decoration: none;
}
.nav-link.is-active {
  color: var(--primary);
  background: color-mix(in srgb, var(--primary) 10%, transparent);
}`,
	},
}

var semanticAliases = map[string][]string{
	"form":      {"form-group", "form-label", "form-input", "form-select", "form-textarea", "field-input"},
	"top-bar":   {"brand-icon-box", "brand-badge", "metric-card"},
	"app-shell": {"app-main", "app-sidebar", "sidebar-link", "nav-link"},
}

// RenderSemanticCSS generates the CSS rules for semantic components whose triggers are matched.
func RenderSemanticCSS(usedTriggers map[string]bool) string {
	var b strings.Builder
	for _, comp := range SemanticComponents {
		matched := usedTriggers[comp.Trigger] || usedTriggers[strings.ToLower(comp.Name)]
		if !matched {
			for _, alias := range semanticAliases[comp.Trigger] {
				if usedTriggers[alias] {
					matched = true
					break
				}
			}
		}
		if matched {
			b.WriteString(comp.CSS)
			b.WriteString("\n\n")
		}
	}
	return b.String()
}
