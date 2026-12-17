package widget

// style.go — inline style constants for widget rendering.
// Naming these strings keeps the visual language to a single edit per value
// instead of scattering literals through the render functions. Every value
// resolves through a --ui-* custom property so callers can override the
// palette without editing this file.
const (
	styleMutedText   = `style="color:var(--ui-muted)"`
	styleCardHeader  = ` style="display:flex; justify-content:space-between; align-items:flex-start;"`
	styleCardFooter  = ` style="border-top:1px solid var(--ui-border-subtle, rgba(226, 222, 212, 0.6)); padding-top:0.75rem; margin-top:1rem;"`
	styleHeading     = ` style="margin:0.5rem 0; font-weight:800"`
	styleDividerRule = ` style="border:none; border-top:1px solid var(--ui-border-subtle, rgba(226, 222, 212, 0.6)); margin:1.25rem 0;"`
	styleDividerWrap = ` style="display:flex; align-items:center; gap:0.75rem; margin:1.25rem 0;"`
	styleDividerFill = ` style="flex:1; border:none; border-top:1px solid var(--ui-border-subtle, rgba(226, 222, 212, 0.6));"`
	styleDividerText = ` style="font-size:0.75rem; font-weight:700; color:var(--ui-muted); text-transform:uppercase;"`
	styleAlertIcon   = ` style="font-weight:900;"`
	styleModal       = ` style="border:1px solid var(--ui-border-glass, rgba(226, 222, 212, 0.75)); border-radius:var(--ui-radius-lg, 16px); background:var(--ui-bg-glass, rgba(255, 255, 255, 0.85)); backdrop-filter:blur(16px); -webkit-backdrop-filter:blur(16px); box-shadow:0 20px 40px -4px rgba(11, 31, 59, 0.15); padding:0; max-width:540px; width:90%;"`
	styleModalHead   = ` style="padding:1rem 1.25rem; border-bottom:1px solid var(--ui-border-subtle, rgba(226, 222, 212, 0.6)); display:flex; justify-content:space-between; align-items:center;"`
	styleModalTitle  = ` style="margin:0; font-size:1.15rem; font-weight:800;"`
	styleModalClose  = ` style="border:none; background:none; font-size:1.5rem; line-height:1; cursor:pointer;"`
	styleModalBody   = ` style="padding:1.25rem;"`
	styleModalFoot   = ` style="padding:0.75rem 1.25rem; border-top:1px solid var(--ui-border-subtle, rgba(226, 222, 212, 0.6)); background:var(--ui-surface); display:flex; justify-content:flex-end; gap:0.5rem;"`
	styleFormActions = ` style="margin-top:0.5rem;"`
	styleCheckboxRow = ` style="flex-direction:row; align-items:center; gap:0.5rem;"`
)
