package components

import _ "embed"

// LandingCSS is the shared stylesheet of the landing-page section components
// (the "landing" pack). It holds the design tokens for the store-wide page
// width and font and the rules behind the common section props: spacing,
// background, width and visibleOn.
//
// Device visibility is pure CSS: visibleOn="desktop" and visibleOn="mobile"
// become the kiw-vis-desktop and kiw-vis-mobile classes, which media queries
// hide. No script inspects the device, so the server and the browser always
// agree on the markup.
//
// A renderer includes LandingCSS once per page, before the scoped styles of
// the section components it used.
//
//go:embed landing.css
var LandingCSS string

// LandingBreakpoint is the viewport width, in CSS pixels, at which a
// visibleOn="desktop" section starts to show and a visibleOn="mobile" section
// hides. It matches the media queries in LandingCSS.
const LandingBreakpoint = 768
