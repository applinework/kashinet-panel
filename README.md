# 🚀 KashiNet Panel (`3x-ui v3.12.0` Reseller Edition)

![KashiNet Panel v3.12.0](media/kashinet-hero.jpg)

پنل نمایندگی و چندادمین **KashiNet** مبتنی بر آخرین نسخه **MHSanaei 3x-ui v3.12.0** و قابلیت‌های پیشرفته چندادمینی **Heimdall-Panel** — با حفظ کامل دیتابیس، ادمین‌ها، کاربران و اینباندها.

---

## ⚡ نصب و آپدیت سریع (One-Line)

### ۱) نصب جدید روی سرور خام
```bash
bash <(curl -Ls https://raw.githubusercontent.com/applinework/kashinet-panel/main/install.sh)
```

### ۲) آپدیت امن درجا (بدون حذف دیتابیس، ادمین‌ها و کاربران)
```bash
bash <(curl -Ls https://raw.githubusercontent.com/applinework/kashinet-panel/main/upgrade-inplace.sh)
```

### ۳) آپدیت منوی ترمینال (`x-ui`)
```bash
curl -fsSL https://raw.githubusercontent.com/applinework/kashinet-panel/main/x-ui.sh -o /usr/bin/x-ui && chmod +x /usr/bin/x-ui
```

### ۴) نصب نود روی سرور دوم (`1-Click mTLS Node`)
از داخل پنل ← صفحه **Nodes** ← دکمه **`Quick Install Node (1-Click mTLS)`** دستور آماده را کپی و روی سرور نود اجرا کنید.

---

## ✨ معرفی تصویری بخش‌ها و قابلیت‌ها

### 1️⃣ صفحه لاگین اختصاصی (`Crimson Eye Custom Login`)
![KashiNet Custom Login](media/kashinet-login.jpg)
- طراحی شیشه‌ای تاریک (**Crimson Eye Glassmorphic**) با تم نئونی اختصاصی.
- پشتیبانی از احراز هویت دوعاملی (**2FA**)، تغییر زبان و تم (تاریک/روشن) و ورود ایمن نمایندگان و ادمین‌ها.

---

### 2️⃣ داشبورد و مانیتورینگ زنده (`Overview`)
![KashiNet Overview Dashboard](media/kashinet-overview.jpg)
- نمایش لحظه‌ای مصرف **CPU / RAM / Swap**، وضعیت **Xray Core v26.11.9**، آپتایم، ترافیک ارسالی و دریافتی و تعداد کانکشن‌های فعال `TCP/UDP`.
- کنترل سریع ریستارت/توقف هسته و **بکاپ و ریستور** یک‌کلیکی.

---

### 3️⃣ سیستم نمایندگی، نقش‌ها و توکن ربات اختصاصی (`Admins, Roles & Delegated Bot API`)
![KashiNet Admins and Resellers](media/kashinet-admins.jpg)
- تعریف بی‌نهایت **نقش سفارشی (RBAC)** با تعیین دقیق دسترسی‌ها، سقف حجم، سقف تعداد کاربر، تاریخ انقضا و **اینباندهای مجاز**.
- **ایزوله‌سازی ۱۰۰٪ واقعی:** هر نماینده فقط کاربران و اینباندهای مجاز خودش را می‌بیند و مدیریت می‌کند.
- **توکن ربات اختصاصی برای هر نماینده (`Delegated Bot API Token`):** هر اکانتی که ربات نماینده بسازد، دقیقاً با هویت همان نماینده ثبت می‌شود و مصرفش **لحظه‌ای** روی حجم و محدودیت خودش حساب می‌شود.
- **حذف امن ادمین و رول:** با حذف نماینده، کاربران و توکن API اختصاصی‌اش نیز پاک می‌شوند؛ دکمه **`Sync Inbounds to Admin Clients`** برای همگام‌سازی اینباندهای جدید روی تمام کاربران یک نماینده.

---

### 4️⃣ کاربران و اینباندهای چندپروتکله (`Clients & Multi-Protocol Inbounds`)
![KashiNet Clients and Inbounds](media/kashinet-clients.jpg)
- پشتیبانی کامل از پروتکل‌های مدرن: **`VLESS REALITY`**، **`VMess`**، **`Trojan`**، **`Shadowsocks`**، **`AmneziaWG`**، **`TUIC v5`**، **`Hysteria2`**، **`WireGuard`**، **`MTProto`** و **`MASQUE`**.
- محدودیت **IP و تعداد دستگاه (`HWID Limit`)**، لینک سابسکریپشن هوشمند (`Raw` / `JSON` / `Clash`)، کد QR و وضعیت آنلاین لحظه‌ای.

---

### 5️⃣ نودهای تک‌لینکی mTLS و روتینگ هوشمند ایران (`Nodes & Smart Routing`)
![KashiNet Nodes and Routing](media/kashinet-nodes-routing.jpg)
- افزودن و مدیریت چندین سرور از یک پنل مرکزی با رمزنگاری دوطرفه **mTLS** و نصب خودکار تک‌خطی (`Quick Install Node`).
- تمام ۶ تب پیکربندی Xray (`Basic`, `Routing`, `Outbound`, `Balancer`, `DNS`, `Advanced`).
- **پریست تک‌کلیکی شبکه ایران (`Iran Network One-Click Preset`)**، **بلاک خودکار QUIC / UDP 443** برای بهبود سرعت موبایل و اینستاگرام و **حذف تبلیغات (`AdBlock`)**.

---

### 6️⃣ مهاجرت از `PasarGuard` و آپدیت بدون از دست رفتن اطلاعات
- **انتقال بکاپ PasarGuard** (پشتیبانی از `.zip` / `.tar.gz` / `.sql` / `.db` همراه با تفکیک ادمین‌ها، کاربران، اینباندها و هاست‌ها).
- **مایگریشن افزایشی (`Zero-Data-Loss`):** ارتقای امن جداول SQLite و PostgreSQL همراه با بکاپ خودکار قبل از هر آپدیت.

---

## 🖥 منوی مدیریت ترمینال
بعد از نصب دستور `x-ui` را در ترمینال اجرا کنید (`kashinet-panel Management Script`).

## License & Credits
Licensed under **GPL-3.0**. Built on [MHSanaei/3x-ui](https://github.com/MHSanaei/3x-ui) and [Heimdall-Panel](https://github.com/HeimdallStudio/Heimdall-Panel).
