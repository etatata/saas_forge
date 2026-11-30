import { expect } from "@playwright/test";

export function languageNavigation(page) {
  return page.getByRole("navigation", { name: /^(语言|Language)$/ });
}

export async function openLanguageOptions(page) {
  const nav = languageNavigation(page);
  const trigger = nav.getByRole("button");
  await expect(trigger).toHaveAttribute("aria-expanded", "false");
  await trigger.click();
  await expect(trigger).toHaveAttribute("aria-expanded", "true");
  return nav;
}

export async function chooseLanguage(page, label, options) {
  const nav = await openLanguageOptions(page);
  await nav.getByRole("link", { name: label, exact: true }).click(options);
}

export async function checkLanguageKeyboard(page, width) {
  const nav = languageNavigation(page);
  const trigger = nav.getByRole("button", { name: /简体中文/ });
  const options = nav.getByRole("link");
  const current = nav.getByRole("link", { name: "简体中文", exact: true });
  const english = nav.getByRole("link", { name: "English", exact: true });

  await expect(trigger).toHaveAttribute("aria-expanded", "false");
  expect(await trigger.evaluate(el => el.tagName)).toBe("BUTTON");
  await expect(options).toHaveCount(0);
  for (let count = 0; count < 35; count++) {
    if (await trigger.evaluate(el => el === document.activeElement)) break;
    await page.keyboard.press("Tab");
  }
  await expect(trigger).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(trigger).toHaveAttribute("aria-expanded", "true");
  await expect(options).toHaveCount(2);
  await expect(current).toHaveAttribute("aria-current", "page");
  await expect(english).toHaveAttribute("href", /\/en-US(?:\/|$)/);
  for (const [link, locale] of [[current, "zh-CN"], [english, "en-US"]]) {
    await expect(link).toHaveAttribute("lang", locale);
    await expect(link).toHaveAttribute("hreflang", locale);
    const box = await link.boundingBox();
    expect(box).not.toBeNull();
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(width);
    expect(box.y).toBeGreaterThanOrEqual(0);
    expect(box.y + box.height).toBeLessThanOrEqual(740);
  }
  await page.keyboard.press("Tab");
  await expect(options.first()).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(trigger).toBeFocused();
  await expect(trigger).toHaveAttribute("aria-expanded", "false");
  await page.keyboard.press("Space");
  await expect(trigger).toHaveAttribute("aria-expanded", "true");

  const location = page.url();
  const historyLength = await page.evaluate(() => history.length);
  const documents = [];
  const onRequest = request => { if (request.isNavigationRequest()) documents.push(request); };
  page.on("request", onRequest);
  try {
    await current.click();
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(page.url()).toBe(location);
    expect(await page.evaluate(() => history.length)).toBe(historyLength);
    expect(documents).toHaveLength(0);
  } finally {
    page.off("request", onRequest);
  }
  await trigger.click();
  await page.getByRole("main").getByRole("heading").first().click();
  await expect(trigger).toHaveAttribute("aria-expanded", "false");
  await trigger.click();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Tab");
  await expect(options.last()).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(trigger).toHaveAttribute("aria-expanded", "false");
}
