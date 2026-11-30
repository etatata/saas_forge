import { expect, test } from "@playwright/test";
import { checkLanguageKeyboard, chooseLanguage } from "./language-dropdown.mjs";

const user = process.env.USER_ORIGIN ?? "http://localhost:3000";
const admin = process.env.ADMIN_ORIGIN ?? "http://admin.localhost:3000";
for (const [title, origin, route] of [
  ["pricing", user, "/zh-CN/pricing"],
  ["admin sign in", admin, "/admin/zh-CN/login"],
]) {
  test(title + " supports keyboard and pointer language selection at 320px", async ({page}) => {
    await page.setViewportSize({width: 320, height: 740});
    await page.goto(origin + route);
    await checkLanguageKeyboard(page, 320);
    await chooseLanguage(page, "English");
    await expect(page).toHaveURL(origin + route.replace("zh-CN", "en-US"));
  });
}
