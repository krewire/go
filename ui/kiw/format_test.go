package kiw

import "testing"

func TestFormatBasicAndIdempotent(t *testing.T) {
	in := "---\ntitle: Demo  \nlayout: Base\n---\n\n\n\n<div>  \n<if={count > 0}>\n<Card title=\"Hi\" >\n<p>{title}</p>\n</Card>\n<else if={loading}>\n<Spinner />\n<else>\n<Empty />\n</if>\n\n\n<for item, i in={items}>\n<li>{i}: {item.name}</li>\n</for>\n<img src=\"/a.png\" alt=\"A\">\n<style>\n.card {\n  color: red;\n}\n</style>\n</div>\n"
	want := `---
title: Demo
layout: Base
---

<div>
  <if={count > 0}>
    <Card title="Hi" >
      <p>{title}</p>
    </Card>
  <else if={loading}>
    <Spinner />
  <else>
    <Empty />
  </if>

  <for item, i in={items}>
    <li>{i}: {item.name}</li>
  </for>
  <img src="/a.png" alt="A">
  <style>
.card {
  color: red;
}
  </style>
</div>
`
	got := Format(in)
	if got != want {
		t.Fatalf("Format mismatch:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
	if again := Format(got); again != got {
		t.Fatalf("Format is not idempotent:\n--- first ---\n%s--- second ---\n%s", got, again)
	}
}

func TestFormatMultiLineTagsAndLegacyBlocks(t *testing.T) {
	in := "<section>\n<Card\ntitle=\"Demo\"\nvariant=\"primary\"\n>\n{#if ok}\n<span>yes</span>\n{:else}\n<span>no</span>\n{/if}\n</Card>\n</section>\n"
	want := `<section>
  <Card
    title="Demo"
    variant="primary"
  >
    {#if ok}
      <span>yes</span>
    {:else}
      <span>no</span>
    {/if}
  </Card>
</section>
`
	got := Format(in)
	if got != want {
		t.Fatalf("Format mismatch:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
	if again := Format(got); again != got {
		t.Fatalf("Format is not idempotent:\n%s", again)
	}
}

func TestFormatEmptyAndCRLF(t *testing.T) {
	if got := Format("   \r\n\t "); got != "" {
		t.Errorf("expected empty string, got %q", got)
	}
	if got := Format("<div>\r\n<p>hi</p>\r\n</div>\r\n"); got != "<div>\n  <p>hi</p>\n</div>\n" {
		t.Errorf("CRLF format = %q", got)
	}
}

func TestFormatMultiLineOpenTagClosingOnSameLine(t *testing.T) {
	in := "<if={ok}>\n  <button type=\"button\"\n    class=\"copy\"\n    aria-label=\"Copy\">Copy</button>\n</if>\n<style>\n.a {}\n</style>\n"
	want := "<if={ok}>\n  <button type=\"button\"\n    class=\"copy\"\n    aria-label=\"Copy\">Copy</button>\n</if>\n<style>\n.a {}\n</style>\n"
	got := Format(in)
	if got != want {
		t.Fatalf("Format drifted depth:\n--- got ---\n%s--- want ---\n%s", got, want)
	}
}
