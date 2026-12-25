package components_test

import (
	"strings"
	"testing"

	"pkg.krewire.com/go/ui/components"
)

func TestEveryEmbeddedComponentIsReadable(t *testing.T) {
	entries, err := components.FS.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}

	var count int
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".kiw") {
			continue
		}
		count++
		body, err := components.FS.ReadFile(e.Name())
		if err != nil {
			t.Errorf("%s: read: %v", e.Name(), err)
			continue
		}
		if strings.TrimSpace(string(body)) == "" {
			t.Errorf("%s: component is empty", e.Name())
		}

		name := strings.TrimSuffix(e.Name(), ".kiw")
		if _, exists := components.Registry[name]; !exists {
			t.Errorf("%s: exists in embedded FS but is missing from Registry", e.Name())
		}
	}

	if count != 105 {
		t.Fatalf("expected 105 .kiw components, got %d", count)
	}
}

func TestListAndGet(t *testing.T) {
	list := components.List()
	if len(list) != 105 {
		t.Fatalf("expected 105 components in List(), got %d", len(list))
	}

	body, err := components.Get("Button")
	if err != nil {
		t.Fatalf("Get(Button) failed: %v", err)
	}
	if !strings.Contains(string(body), "button") {
		t.Errorf("expected Button.kiw to contain button tag/class, got: %s", string(body)[:100])
	}

	// Should also work with .kiw extension
	body2, err := components.Get("HStack.kiw")
	if err != nil {
		t.Fatalf("Get(HStack.kiw) failed: %v", err)
	}
	if len(body2) == 0 {
		t.Errorf("expected non-empty HStack.kiw")
	}

	// Test newly introduced components
	newComponents := []string{
		"Toast", "Skeleton", "Banner", "Empty", "Stat",
		"Timeline", "Accordion", "Tag", "Pagination", "Popover",
		"Dropdown", "SearchInput", "Slider", "ButtonGroup", "ActionMenu",
	}

	for _, name := range newComponents {
		data, err := components.Get(name)
		if err != nil {
			t.Errorf("Get(%s) failed: %v", name, err)
			continue
		}
		if len(data) == 0 {
			t.Errorf("expected non-empty body for %s.kiw", name)
		}
	}

	// Non-existent component
	_, err = components.Get("NonExistent")
	if err == nil {
		t.Errorf("expected error for non-existent component, got nil")
	}
}

func TestComponentDataAttributes(t *testing.T) {
	// Components that are expected to carry data-component for debugging, testing, and accessibility inspection
	probed := []string{
		"Button", "Card", "Alert", "Callout", "Section", "Container",
		"Box", "Flex", "Grid", "HStack", "VStack", "Stack", "Modal",
		"Drawer", "Dropdown", "ActionMenu", "Toast", "Banner", "Tag",
		"Badge", "Input", "Select", "Textarea", "Checkbox", "Radio",
		"Tabs", "Table", "Pagination", "Skeleton", "Stat", "Empty",
	}

	for _, name := range probed {
		data, err := components.Get(name)
		if err != nil {
			t.Fatalf("Get(%s) failed: %v", name, err)
		}
		expectedAttr := `data-component="` + name + `"`
		if !strings.Contains(string(data), expectedAttr) {
			t.Errorf("expected %s.kiw to contain %s", name, expectedAttr)
		}
	}
}

func TestCodeAndTerminalHideScrollbarsByDefault(t *testing.T) {
	for _, name := range []string{"Code", "CodeWindow", "Terminal"} {
		data, err := components.Get(name)
		if err != nil {
			t.Fatalf("Get(%s) failed: %v", name, err)
		}
		src := string(data)
		if !strings.Contains(src, "scrollbar-width: none;") {
			t.Errorf("%s.kiw must set scrollbar-width: none by default", name)
		}
		if !strings.Contains(src, "scrollbar-color: transparent transparent;") {
			t.Errorf("%s.kiw must reset scrollbar-color to transparent by default", name)
		}
		if !strings.Contains(src, "::-webkit-scrollbar") || !strings.Contains(src, "display: none;") {
			t.Errorf("%s.kiw must hide ::-webkit-scrollbar by default", name)
		}
	}
}
