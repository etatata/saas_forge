import assert from "node:assert/strict"
import test from "node:test"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import "./admin-render-hooks.ts"

test("field-size buttons match the single-line input across action variants", async () => {
  const { buttonVariants } = await import("../components/ui/button.tsx")
  const { Input } = await import("../components/ui/input.tsx")
  assert.match(renderToStaticMarkup(createElement(Input)), /\bh-10\b/)
  for (const variant of ["default", "outline", "ghost", "destructive"] as const) {
    assert.ok(buttonVariants({ variant, size: "field" }).split(/\s+/).includes("h-10"), variant)
  }
})

test("native choice retains the field name, selected value and disabled option", async () => {
  const { NativeSelect } = await import("../components/ui/native-select.tsx")
  const html = renderToStaticMarkup(createElement(NativeSelect, { name: "provider", defaultValue: "second" },
    createElement("option", { value: "first", disabled: true }, "First"),
    createElement("option", { value: "second" }, "Second")))
  assert.match(html, /<select\b[^>]*name="provider"/)
  assert.match(html, /<option(?=[^>]*value="first")(?=[^>]*disabled)[^>]*>First/)
  assert.match(html, /<option(?=[^>]*value="second")(?=[^>]*selected)[^>]*>Second/)
})

test("field label, description and error are associated with the actual textarea", async () => {
  const { Textarea } = await import("../components/ui/textarea.tsx")
  const { FormField } = await import("../components/ui/form-field.tsx")
  const html = renderToStaticMarkup(createElement(FormField, { id: "reason", label: "Reason", description: "Details", error: "Required",
    children: createElement(Textarea, { name: "message", defaultValue: "Draft text" }) }))
  assert.match(html, /<label[^>]*for="reason"[^>]*>Reason/)
  const textarea = html.match(/<textarea\b[^>]*>/)?.[0] ?? ""
  assert.match(textarea, /id="reason"/)
  assert.match(textarea, /name="message"/)
  assert.match(textarea, /aria-invalid="true"/)
  const describedBy = textarea.match(/aria-describedby="([^"]+)"/)?.[1].split(/\s+/) ?? []
  for (const copy of ["Details", "Required"]) {
    assert.ok(describedBy.some(id => html.includes('id="' + id + '"') && new RegExp('id="' + id + '"[^>]*>' + copy).test(html)), copy)
  }
  assert.ok(html.includes(">Draft text</textarea>"))
})
