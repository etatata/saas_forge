import { resolveLocale } from "./i18n.ts"

const zh = {
  login: "Admin 登录", activate: "激活账号", verify: "验证邮箱", reset: "重设密码",
  loginDescription: "仅限获授权的平台管理账号，登录需要 MFA 验证码。", separateAccount: "用户工作空间账号无法用于后台登录。",
  activateDescription: "设置登录密码并绑定 MFA 验证器后即可登录运营后台。", resetDescription: "重设后旧会话全部撤销，登录仍需 MFA 验证码。",
  internal: "仅内部", goToConsole: "进入运营后台", network: "网络连接失败，请保留输入并重试。",
  requestAccepted: "请求已受理。如果账号符合条件，将向该邮箱发送链接，请检查收件箱。", verified: "邮箱已验证，请返回登录。",
  passwordUpdated: "密码已更新，旧会话已撤销，请重新登录。", reauthenticated: "重新验证成功，有效期为五分钟。",
  newPassword: "新密码（12–72 字节）", working: "处理中…", confirmEmail: "确认验证邮箱", updatePassword: "更新密码",
  back: "返回登录", signedIn: "已登录", logout: "安全退出", security: "重新验证与修改密码",
  currentPassword: "当前密码", freshCode: "新的 MFA 验证码", reauth: "重新验证", changePassword: "修改密码并退出全部会话",
  email: "邮箱", password: "密码", mfa: "MFA 验证码", signingIn: "登录中…", signIn: "登录",
  accountHelp: "验证邮箱 / 忘记密码", accountEmail: "账号邮箱", requestLink: "申请链接", recover: "找回密码", requestEmail: "申请邮件链接",
  passwordLength: "密码长度需为 12–72 字节。", passwordMismatch: "两次输入的密码不一致。", reading: "正在读取激活链接…",
  activated: "账号已激活。请使用邮箱、新密码和验证器中的新验证码登录。", activateLogin: "前往后台登录",
  missingToken: "激活链接不完整，请从激活邮件中重新打开，或联系账号管理员重发。",
  activationSteps: "激活分两步：先在验证器应用中添加 MFA 密钥，再设置登录密码并输入验证码。链接 24 小时内有效且只能使用一次。",
  start: "开始激活", activatingAccount: "激活账号", manualKey: "在验证器应用中手动添加以下密钥（基于时间，6 位，30 秒）",
  secret: "MFA 密钥", showUri: "显示配置链接（可复制到支持 otpauth 的应用）", secretInfo: "密钥只在此页面显示。重新生成后，旧密钥立即作废。",
  regenerate: "重新生成密钥", setPassword: "设置密码（12–72 字节）", confirmPassword: "再次输入密码", code: "验证器中的 6 位验证码",
  activating: "激活中…", finish: "完成激活", checking: "正在核对后台访问权限…", blocked: "当前页面无法继续访问",
  checkHint: "确认当前后台账号后继续。", retry: "重新核对", adminLogin: "后台登录", changed: "账号或权限已变化，正在重新载入。",
  overviewDescription: "选择业务模块查看当前数据。操作权限由服务端实时核对。", unavailable: "暂未开放", callDetail: "AI 调用详情",
  invalidLogin: "邮箱、密码或验证码有误。",
}

const en: Record<keyof typeof zh, string> = {
  login: "Admin sign in", activate: "Activate account", verify: "Verify email", reset: "Reset password",
  loginDescription: "Use your authorized admin account and MFA code to sign in.", separateAccount: "Workspace accounts cannot sign in to the admin console.",
  activateDescription: "Set a password and connect your authenticator to access the admin console.", resetDescription: "Resetting your password revokes existing sessions. MFA is required to sign in.",
  internal: "Internal access", goToConsole: "Open admin console", network: "Connection failed. Keep your input and try again.",
  requestAccepted: "Request received. If the account is eligible, a link will be sent to its email address.", verified: "Email verified. You can sign in now.",
  passwordUpdated: "Password updated and previous sessions revoked. Sign in again.", reauthenticated: "Identity confirmed for five minutes.",
  newPassword: "New password (12–72 bytes)", working: "Processing…", confirmEmail: "Verify email", updatePassword: "Update password",
  back: "Back to sign in", signedIn: "Signed in as", logout: "Sign out", security: "Verify identity or change password",
  currentPassword: "Current password", freshCode: "New MFA code", reauth: "Verify identity", changePassword: "Change password and sign out of all sessions",
  email: "Email", password: "Password", mfa: "MFA code", signingIn: "Signing in…", signIn: "Sign in",
  accountHelp: "Verify email or reset password", accountEmail: "Account email", requestLink: "Link purpose", recover: "Reset password", requestEmail: "Request email link",
  passwordLength: "Use a password between 12 and 72 bytes.", passwordMismatch: "The passwords do not match.", reading: "Reading activation link…",
  activated: "Account activated. Sign in with your email, new password, and a fresh authenticator code.", activateLogin: "Sign in to admin",
  missingToken: "The activation link is incomplete. Open the link in your email or ask your administrator to resend it.",
  activationSteps: "Add an MFA key to your authenticator, then set your password and enter the verification code. The link is valid for 24 hours and can be used once.",
  start: "Start activation", activatingAccount: "Account to activate", manualKey: "Manually add this time-based key to your authenticator (6 digits, 30 seconds)",
  secret: "MFA key", showUri: "Show setup link for apps that support otpauth", secretInfo: "This key is only displayed here. Generating a new key immediately invalidates the previous key.",
  regenerate: "Generate new key", setPassword: "Set password (12–72 bytes)", confirmPassword: "Confirm password", code: "Six-digit authenticator code",
  activating: "Activating…", finish: "Complete activation", checking: "Checking admin access…", blocked: "This page cannot be accessed",
  checkHint: "Confirming your admin account.", retry: "Check again", adminLogin: "Admin sign in", changed: "Your account or permissions changed. Reloading…",
  overviewDescription: "Choose a module to review current data. The server checks permissions for every action.", unavailable: "Unavailable", callDetail: "AI call details",
  invalidLogin: "The email, password, or MFA code is incorrect.",
}

export function adminAuthMessages(locale: string = "zh-CN") {
  return resolveLocale(locale) === "en-US" ? en : zh
}
