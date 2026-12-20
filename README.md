# KashiNet Panel (`3x-ui v3.12.0` Reseller Edition)

پنل نمایندگی و چندادمین **KashiNet** مبتنی بر آخرین نسخه **MHSanaei 3x-ui v3.12.0** و قابلیت‌های نمایندگی **Heimdall-Panel** با حفظ کامل دیتابیس، ادمین‌ها، کاربران و اینباندها.

---

## نصب و آپدیت سریع (One-Line)

### ۱) آپدیت درجا (حفظ کامل دیتابیس، ادمین‌ها و کاربران)
```bash
bash <(curl -Ls https://raw.githubusercontent.com/applinework/kashinet-panel/main/upgrade-inplace.sh)
```

### ۲) نصب از صفر روی سرور جدید
```bash
bash <(curl -Ls https://raw.githubusercontent.com/MHSanaei/3x-ui/v3.12.0/install.sh) && bash <(curl -Ls https://raw.githubusercontent.com/applinework/kashinet-panel/main/upgrade-inplace.sh)
```

### ۳) آپدیت منوی ترمینال (`x-ui`)
```bash
curl -fsSL https://raw.githubusercontent.com/applinework/kashinet-panel/main/x-ui.sh -o /usr/bin/x-ui && chmod +x /usr/bin/x-ui
```

### ۴) نصب نود روی سرور دوم (1-Click mTLS Node)
از داخل پنل ← صفحه **Nodes** ← دکمه **Quick Install Node (1-Click mTLS)** دستور آماده را کپی و روی سرور نود اجرا کنید.

---

## ویژگی‌های کلیدی
- **سیستم نمایندگی و چندادمین (RBAC):** مدیریت نقش‌ها (`owner`, `administrator`, `operator` و نقش‌های سفارشی)، سهمیه حجم ادمین، قطع/وصل خودکار کلاینت‌های ادمین، همگام‌سازی اینباندها و توکن اختصاصی Bot API برای هر ادمین.
- **هسته `3x-ui v3.12.0`:** Xray-core v26.11.9، پشتیبانی از VLESS/VMess/Trojan/Shadowsocks/WireGuard/AmneziaWG/TUIC v5/Hysteria2/MTProto/MASQUE، محدودیت HWID، Multi-Device WireGuard، Sub Balancers، Reality Watch و سرور MCP.
- **رابط کاربری اختصاصی:** قالب **Glassy V2** با منوی کپسولی بالا، داشبورد **Orbix Bento**، صفحه لاگین **Crimson Eye**، پشتیبانی از تم تاریک/روشن و تب‌های کامل **Xray Config**.
- **مایگریشن امن (Zero-Data-Loss):** ارتقای افزایشی جداول SQLite و PostgreSQL بدون پاک شدن ادمین‌ها، کاربران، توکن‌ها یا اینباندها (به همراه بکاپ خودکار قبل از هر آپدیت).

---

## منوی مدیریت
بعد از نصب دستور `x-ui` را در ترمینال اجرا کنید (`kashinet-panel Management Script`).

## License & Credits
Licensed under **GPL-3.0**. Built on [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) and [Heimdall-Panel](https://github.com/HeimdallStudio/Heimdall-Panel).
