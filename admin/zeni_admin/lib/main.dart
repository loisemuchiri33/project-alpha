import 'package:dio/dio.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:url_launcher/url_launcher.dart';
import 'workers_activity_pages.dart';
import 'theme.dart';
import 'login_premium.dart';

/// Desktop-first scrolling: mouse wheel, trackpad, click-drag, touch.
class ZeniScrollBehavior extends MaterialScrollBehavior {
  @override
  Set<PointerDeviceKind> get dragDevices => {
        PointerDeviceKind.mouse,
        PointerDeviceKind.touch,
        PointerDeviceKind.trackpad,
        PointerDeviceKind.stylus,
        PointerDeviceKind.unknown,
      };

  @override
  ScrollPhysics getScrollPhysics(BuildContext context) {
    return const AlwaysScrollableScrollPhysics(parent: ClampingScrollPhysics());
  }

  @override
  Widget buildScrollbar(BuildContext context, Widget child, ScrollableDetails details) {
    return Scrollbar(
      controller: details.controller,
      thumbVisibility: true,
      trackVisibility: true,
      interactive: true,
      child: child,
    );
  }
}

/// Page chrome: vertical + horizontal mouse scroll for ops desktops.
class OpsPage extends StatelessWidget {
  final Widget child;
  final EdgeInsetsGeometry padding;
  const OpsPage({super.key, required this.child, this.padding = const EdgeInsets.all(24)});

  @override
  Widget build(BuildContext context) {
    // Simple vertical scroll only — nested horizontal scrollbars caused
    // unbounded constraints, empty body, and unresponsive hit-testing.
    return ScrollConfiguration(
      behavior: ZeniScrollBehavior(),
      child: LayoutBuilder(
        builder: (context, constraints) {
          return Scrollbar(
            thumbVisibility: true,
            child: SingleChildScrollView(
              physics: const AlwaysScrollableScrollPhysics(
                parent: BouncingScrollPhysics(),
              ),
              child: ConstrainedBox(
                constraints: BoxConstraints(
                  minWidth: constraints.maxWidth.isFinite ? constraints.maxWidth : 0,
                  minHeight: constraints.maxHeight.isFinite ? constraints.maxHeight : 0,
                ),
                child: Padding(padding: padding, child: child),
              ),
            ),
          );
        },
      ),
    );
  }
}

const apiBase = String.fromEnvironment(
  'API_BASE',
  defaultValue: 'http://localhost:8080/api/v1',
);

/// Holds session tokens + staff profile after login.
class Session {
  final String accessToken;
  final String refreshToken;
  final String role;
  final String name;
  final String phone;
  final bool demoMode;

  const Session({
    required this.accessToken,
    required this.refreshToken,
    required this.role,
    required this.name,
    required this.phone,
    this.demoMode = false,
  });

  bool get canApprove => role == 'admin' || role == 'superadmin' || demoMode;

  /// Disburse is CEO/admin only (matches backend AdminRequired + role gate).
  bool get canDisburse => role == 'admin' || role == 'superadmin' || demoMode;
  /// Ledger CSV/PDF download — admin + CEO only (workers may view only).
  bool get canExportLedger => role == 'admin' || role == 'superadmin' || demoMode;
  /// Worker activity PDF — CEO only.
  bool get canExportWorkerActivity => role == 'superadmin' || demoMode;
}

class SessionNotifier extends StateNotifier<Session?> {
  SessionNotifier() : super(null);
  void set(Session? s) => state = s;
  void clear() => state = null;
}

final sessionProvider =
    StateNotifierProvider<SessionNotifier, Session?>((ref) => SessionNotifier());

/// Dark / light preference for the ops desk (persists for the process lifetime).
final themeModeProvider = StateProvider<ThemeMode>((ref) => ThemeMode.dark);

final dioProvider = Provider<Dio>((ref) {
  final dio = Dio(BaseOptions(
    baseUrl: apiBase,
    connectTimeout: const Duration(seconds: 12),
    receiveTimeout: const Duration(seconds: 20),
    headers: {'Content-Type': 'application/json'},
  ));
  dio.interceptors.add(InterceptorsWrapper(onRequest: (opts, handler) {
    final s = ref.read(sessionProvider);
    if (s != null && s.accessToken.isNotEmpty && !s.demoMode) {
      opts.headers['Authorization'] = 'Bearer ${s.accessToken}';
    }
    handler.next(opts);
  }));
  return dio;
});

void main() {
  runApp(const ProviderScope(child: ZeniAdminApp()));
}

class ZeniAdminApp extends ConsumerWidget {
  const ZeniAdminApp({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final session = ref.watch(sessionProvider);
    final router = GoRouter(
      initialLocation: session == null ? '/' : '/app/dashboard',
      refreshListenable: _RouterRefresh(ref),
      redirect: (ctx, state) {
        final loggedIn = ref.read(sessionProvider) != null;
        final onLogin = state.matchedLocation == '/';
        if (!loggedIn && !onLogin) return '/';
        if (loggedIn && onLogin) return '/app/dashboard';
        return null;
      },
      routes: [
        GoRoute(path: '/', builder: (_, __) => const PremiumLoginPage()),
        ShellRoute(
          builder: (context, state, child) => OpsShell(child: child),
          routes: [
            GoRoute(path: '/app/dashboard', builder: (_, __) => const DashboardPage()),
            GoRoute(path: '/app/queue', builder: (_, __) => const LoanQueuePage()),
            GoRoute(path: '/app/borrowers', builder: (_, __) => const BorrowersPage()),
            GoRoute(path: '/app/ledger', builder: (_, __) => const LedgerPage()),
            GoRoute(path: '/app/workers', builder: (_, __) => const WorkersPage()),
            GoRoute(path: '/app/activity', builder: (_, __) => const ActivityPage()),
            GoRoute(path: '/app/health', builder: (_, __) => const HealthPage()),
          ],
        ),
      ],
    );

    final themeMode = ref.watch(themeModeProvider);
    return MaterialApp.router(
      title: 'ZENI Ops',
      debugShowCheckedModeBanner: false,
      scrollBehavior: ZeniScrollBehavior(),
      theme: ZeniOpsTheme.light,
      darkTheme: ZeniOpsTheme.dark,
      themeMode: themeMode,
      routerConfig: router,
    );
  }
}

/// Makes GoRouter rebuild on session changes.
class _RouterRefresh extends ChangeNotifier {
  _RouterRefresh(this.ref) {
    ref.listen<Session?>(sessionProvider, (_, __) => notifyListeners());
  }
  final WidgetRef ref;
}

// ─── Login ───────────────────────────────────────────────────────────────────

class LoginPage extends ConsumerStatefulWidget {
  const LoginPage({super.key});
  @override
  ConsumerState<LoginPage> createState() => _LoginPageState();
}

class _LoginPageState extends ConsumerState<LoginPage> {
  final phone = TextEditingController();
  final email = TextEditingController();
  final password = TextEditingController();
  final otpCode = TextEditingController();
  bool loading = false;
  String? error;

  /// After password succeeds, staff must enter email OTP.
  bool awaitingOtp = false;
  String? pendingUserId;
  String? emailHint;

  Future<void> _login() async {
    setState(() {
      loading = true;
      error = null;
    });
    try {
      final dio = ref.read(dioProvider);
      final body = <String, dynamic>{'password': password.text};
      final e = email.text.trim();
      final p = phone.text.trim();
      if (e.isNotEmpty) body['email'] = e;
      if (p.isNotEmpty) body['phone'] = p;
      if (e.isEmpty && p.isEmpty) {
        setState(() => error = 'Enter phone or email');
        return;
      }
      final res = await dio.post('/auth/login', data: body);
      final raw = res.data;
      final data = raw is Map && raw['data'] is Map ? raw['data'] as Map : raw as Map;

      // Staff 2-step: email OTP required
      if (data['requires_email_otp'] == true) {
        setState(() {
          awaitingOtp = true;
          pendingUserId = data['user_id']?.toString();
          emailHint = data['email_hint']?.toString() ?? 'your email';
          error = null;
        });
        return;
      }

      await _applySession(data);
    } catch (e) {
      setState(() => error =
          'Login failed. Check API, credentials, and staff role.\nTip: use Demo Mode below without a server.');
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  Future<void> _verifyOtp() async {
    final code = otpCode.text.trim();
    if (code.isEmpty || pendingUserId == null) {
      setState(() => error = 'Enter the code from your email');
      return;
    }
    setState(() {
      loading = true;
      error = null;
    });
    try {
      final dio = ref.read(dioProvider);
      final res = await dio.post('/auth/staff/verify-email-otp', data: {
        'user_id': pendingUserId,
        'code': code,
      });
      final raw = res.data;
      final data = raw is Map && raw['data'] is Map ? raw['data'] as Map : raw as Map;
      await _applySession(data);
    } catch (e) {
      setState(() => error = 'Invalid or expired code. Try again or sign in to resend.');
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  Future<void> _applySession(Map data) async {
    final access = data['access_token']?.toString() ?? '';
    final refresh = data['refresh_token']?.toString() ?? '';
    final user = data['user'] is Map ? data['user'] as Map : {};
    final role = user['role']?.toString() ?? 'user';
    if (role != 'admin' && role != 'superadmin' && role != 'agent') {
      setState(() => error = 'This account is not staff. Set users.role = admin in DB.');
      return;
    }
    final name =
        '${user['first_name'] ?? ''} ${user['last_name'] ?? ''}'.trim();
    ref.read(sessionProvider.notifier).set(Session(
          accessToken: access,
          refreshToken: refresh,
          role: role,
          name: name.isEmpty ? 'Staff' : name,
          phone: user['phone']?.toString() ?? phone.text,
        ));
    if (mounted) context.go('/app/dashboard');
  }

  void _enterDemo() {
    ref.read(sessionProvider.notifier).set(const Session(
          accessToken: 'demo',
          refreshToken: 'demo',
          role: 'admin',
          name: 'Demo Underwriter',
          phone: '254700000000',
          demoMode: true,
        ));
    context.go('/app/dashboard');
  }

  void _backToPassword() {
    setState(() {
      awaitingOtp = false;
      pendingUserId = null;
      emailHint = null;
      otpCode.clear();
      error = null;
    });
  }

  @override
  void dispose() {
    phone.dispose();
    email.dispose();
    password.dispose();
    otpCode.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Container(
        decoration: const BoxDecoration(
          gradient: LinearGradient(
            colors: [Color(0xFF01579B), Color(0xFF0A1628)],
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
          ),
        ),
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 420),
            child: Card(
              elevation: 8,
              child: Padding(
                padding: const EdgeInsets.all(28),
                child: Column(mainAxisSize: MainAxisSize.min, children: [
                  const Text('ZENI Ops',
                      style: TextStyle(fontSize: 28, fontWeight: FontWeight.bold)),
                  const SizedBox(height: 8),
                  Text(
                    awaitingOtp
                        ? 'Enter the code sent to $emailHint'
                        : 'Staff sign-in (email code required)',
                    textAlign: TextAlign.center,
                    style: TextStyle(color: Colors.grey.shade700),
                  ),
                  const SizedBox(height: 24),
                  if (!awaitingOtp) ...[
                    TextField(
                      controller: phone,
                      keyboardType: TextInputType.phone,
                      decoration: const InputDecoration(
                        labelText: 'Phone (optional if email set)',
                        hintText: '2547…',
                        border: OutlineInputBorder(),
                        prefixIcon: Icon(Icons.phone),
                      ),
                    ),
                    const SizedBox(height: 12),
                    TextField(
                      controller: email,
                      keyboardType: TextInputType.emailAddress,
                      decoration: const InputDecoration(
                        labelText: 'Email (optional if phone set)',
                        hintText: 'staff@zeni.loan',
                        border: OutlineInputBorder(),
                        prefixIcon: Icon(Icons.email_outlined),
                      ),
                    ),
                    const SizedBox(height: 12),
                    TextField(
                      controller: password,
                      obscureText: true,
                      decoration: const InputDecoration(
                        labelText: 'Password',
                        border: OutlineInputBorder(),
                        prefixIcon: Icon(Icons.lock_outline),
                      ),
                      onSubmitted: (_) => loading ? null : _login(),
                    ),
                  ] else ...[
                    TextField(
                      controller: otpCode,
                      keyboardType: TextInputType.number,
                      maxLength: 6,
                      autofocus: true,
                      decoration: const InputDecoration(
                        labelText: 'Email verification code',
                        hintText: '6-digit code',
                        border: OutlineInputBorder(),
                        prefixIcon: Icon(Icons.pin_outlined),
                      ),
                      onSubmitted: (_) => loading ? null : _verifyOtp(),
                    ),
                  ],
                  if (error != null) ...[
                    const SizedBox(height: 12),
                    Text(error!, style: const TextStyle(color: Colors.red, fontSize: 13)),
                  ],
                  const SizedBox(height: 24),
                  FilledButton(
                    onPressed: loading
                        ? null
                        : (awaitingOtp ? _verifyOtp : _login),
                    style: FilledButton.styleFrom(
                      minimumSize: const Size(double.infinity, 48),
                    ),
                    child: loading
                        ? const SizedBox(
                            width: 22,
                            height: 22,
                            child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                          )
                        : Text(awaitingOtp ? 'Verify code' : 'Sign in'),
                  ),
                  if (awaitingOtp) ...[
                    const SizedBox(height: 8),
                    TextButton(
                      onPressed: loading ? null : _backToPassword,
                      child: const Text('Back to password'),
                    ),
                  ] else ...[
                    const SizedBox(height: 12),
                    TextButton(
                      onPressed: _enterDemo,
                      child: const Text('Enter demo mode (offline)'),
                    ),
                  ],
                ]),
              ),
            ),
          ),
        ),
      ),
    );
  }
}


// ─── Shell ───────────────────────────────────────────────────────────────────

class OpsShell extends ConsumerWidget {
  final Widget child;
  const OpsShell({super.key, required this.child});

  static const _destinations = [
    (Icons.dashboard_outlined, Icons.dashboard, 'Portfolio'),
    (Icons.pending_actions_outlined, Icons.pending_actions, 'Queue'),
    (Icons.contact_phone_outlined, Icons.contact_phone, 'Contacts'),
    (Icons.receipt_long_outlined, Icons.receipt_long, 'Ledger'),
    (Icons.groups_outlined, Icons.groups, 'Workers'),
    (Icons.history, Icons.history, 'Activity'),
    (Icons.monitor_heart_outlined, Icons.monitor_heart, 'Health'),
  ];

  int _index(String loc) {
    if (loc.contains('queue')) return 1;
    if (loc.contains('borrowers')) return 2;
    if (loc.contains('ledger')) return 3;
    if (loc.contains('workers')) return 4;
    if (loc.contains('activity')) return 5;
    if (loc.contains('health')) return 6;
    return 0;
  }

  void _go(BuildContext context, int i) {
    switch (i) {
      case 0:
        context.go('/app/dashboard');
      case 1:
        context.go('/app/queue');
      case 2:
        context.go('/app/borrowers');
      case 3:
        context.go('/app/ledger');
      case 4:
        context.go('/app/workers');
      case 5:
        context.go('/app/activity');
      case 6:
        context.go('/app/health');
    }
  }

  
  Widget _brandMark(BuildContext context, {double size = 48}) {
    final isDark = Theme.of(context).brightness == Brightness.dark;
    final asset = isDark ? 'assets/zeni_mark_dark.png' : 'assets/zeni_mark_light.png';
    return SizedBox(
      width: size,
      height: size,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(size * 0.18),
        child: Image.asset(
          asset,
          fit: BoxFit.cover,
          filterQuality: FilterQuality.high,
          gaplessPlayback: true,
          errorBuilder: (_, __, ___) => Icon(
            Icons.shield,
            size: size * 0.9,
            color: Theme.of(context).colorScheme.primary,
          ),
        ),
      ),
    );
  }

  Future<void> _logout(BuildContext context, WidgetRef ref) async {
    final s = ref.read(sessionProvider);
    if (s != null && !s.demoMode && s.accessToken.isNotEmpty) {
      try {
        await ref.read(dioProvider).post('/admin/logout');
      } catch (_) {}
    }
    ref.read(sessionProvider.notifier).clear();
    if (context.mounted) context.go('/');
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final session = ref.watch(sessionProvider);
    final loc = GoRouterState.of(context).uri.toString();
    final idx = _index(loc);
    final width = MediaQuery.sizeOf(context).width;
    final narrow = width < 900;
    final veryNarrow = width < 600;

    final railDestinations = [
      for (final d in _destinations)
        NavigationRailDestination(
          icon: Icon(d.$1),
          selectedIcon: Icon(d.$2),
          label: Text(d.$3),
        ),
    ];

    Widget topBar({bool showMenu = false}) {
      return Material(
        elevation: 1,
        child: SafeArea(
          bottom: false,
          child: Padding(
            padding: EdgeInsets.symmetric(horizontal: veryNarrow ? 12 : 20, vertical: 10),
            child: Row(
              children: [
                if (showMenu)
                  IconButton(
                    tooltip: 'Menu',
                    onPressed: () => Scaffold.of(context).openDrawer(),
                    icon: const Icon(Icons.menu),
                  ),
                Flexible(
                  child: Text(
                    session?.name ?? 'Staff',
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 16),
                  ),
                ),
                const SizedBox(width: 8),
                Chip(
                  label: Text(session?.role.toUpperCase() ?? '—', style: const TextStyle(fontSize: 11)),
                  visualDensity: VisualDensity.compact,
                  backgroundColor: const Color(0xFF01579B).withOpacity(0.12),
                ),
                const Spacer(),
                if (!veryNarrow)
                  Padding(
                    padding: const EdgeInsets.only(right: 8),
                    child: Text(session?.phone ?? '',
                        style: TextStyle(color: Colors.grey.shade600, fontSize: 13)),
                  ),
                IconButton(
                  tooltip: ref.watch(themeModeProvider) == ThemeMode.dark ? 'Light mode' : 'Dark mode',
                  onPressed: () {
                    final cur = ref.read(themeModeProvider);
                    ref.read(themeModeProvider.notifier).state =
                        cur == ThemeMode.dark ? ThemeMode.light : ThemeMode.dark;
                  },
                  icon: Icon(
                    ref.watch(themeModeProvider) == ThemeMode.dark
                        ? Icons.light_mode_outlined
                        : Icons.dark_mode_outlined,
                  ),
                ),
                IconButton(
                  tooltip: 'Sign out',
                  onPressed: () => _logout(context, ref),
                  icon: const Icon(Icons.logout),
                ),
              ],
            ),
          ),
        ),
      );
    }

    if (narrow) {
      return Scaffold(
        drawer: Drawer(
          child: SafeArea(
            child: ListView(
              padding: const EdgeInsets.symmetric(vertical: 8),
              children: [
                ListTile(
                  leading: _brandMark(context, size: 36),
                  title: const Text('ZENI Ops', style: TextStyle(fontWeight: FontWeight.bold)),
                  subtitle: Text(session?.demoMode == true ? 'DEMO' : (session?.name ?? '')),
                ),
                const Divider(),
                for (var i = 0; i < _destinations.length; i++)
                  ListTile(
                    leading: Icon(idx == i ? _destinations[i].$2 : _destinations[i].$1),
                    title: Text(_destinations[i].$3),
                    selected: idx == i,
                    onTap: () {
                      Navigator.pop(context);
                      _go(context, i);
                    },
                  ),
              ],
            ),
          ),
        ),
        body: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Builder(builder: (ctx) {
              return Material(
                elevation: 1,
                child: SafeArea(
                  bottom: false,
                  child: Padding(
                    padding: EdgeInsets.symmetric(horizontal: veryNarrow ? 8 : 16, vertical: 8),
                    child: Row(
                      children: [
                        IconButton(
                          tooltip: 'Menu',
                          onPressed: () => Scaffold.of(ctx).openDrawer(),
                          icon: const Icon(Icons.menu),
                        ),
                        Flexible(
                          child: Text(
                            session?.name ?? 'Staff',
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 16),
                          ),
                        ),
                        const SizedBox(width: 6),
                        Chip(
                          label: Text(session?.role.toUpperCase() ?? '—', style: const TextStyle(fontSize: 10)),
                          visualDensity: VisualDensity.compact,
                          backgroundColor: const Color(0xFF01579B).withOpacity(0.12),
                        ),
                        const Spacer(),
                        IconButton(
                          tooltip: 'Theme',
                          onPressed: () {
                            final cur = ref.read(themeModeProvider);
                            ref.read(themeModeProvider.notifier).state =
                                cur == ThemeMode.dark ? ThemeMode.light : ThemeMode.dark;
                          },
                          icon: Icon(
                            ref.watch(themeModeProvider) == ThemeMode.dark
                                ? Icons.light_mode_outlined
                                : Icons.dark_mode_outlined,
                          ),
                        ),
                        IconButton(
                          tooltip: 'Sign out',
                          onPressed: () => _logout(context, ref),
                          icon: const Icon(Icons.logout),
                        ),
                      ],
                    ),
                  ),
                ),
              );
            }),
            Expanded(
              child: ScrollConfiguration(
                behavior: ZeniScrollBehavior(),
                child: child,
              ),
            ),
          ],
        ),
      );
    }

    return Scaffold(
      body: Row(
        children: [
          NavigationRail(
            selectedIndex: idx,
            onDestinationSelected: (i) => _go(context, i),
            labelType: width < 1100 ? NavigationRailLabelType.selected : NavigationRailLabelType.all,
            leading: Padding(
              padding: const EdgeInsets.fromLTRB(4, 24, 4, 16),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  _brandMark(context, size: 48),
                  const SizedBox(height: 6),
                  Text(
                    'ZENI',
                    style: TextStyle(
                      fontWeight: FontWeight.w800,
                      letterSpacing: 1.4,
                      fontSize: 11,
                      color: Theme.of(context).colorScheme.primary,
                    ),
                  ),
                  if (session?.demoMode == true) ...[
                    const SizedBox(height: 6),
                    Text(
                      'DEMO',
                      style: TextStyle(
                        fontSize: 9,
                        fontWeight: FontWeight.w700,
                        letterSpacing: 1.0,
                        color: Colors.orange.shade300,
                      ),
                    ),
                  ],
                ],
              ),
            ),

            trailing: Expanded(
              child: Align(
                alignment: Alignment.bottomCenter,
                child: Padding(
                  padding: const EdgeInsets.only(bottom: 16),
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      IconButton(
                        tooltip: ref.watch(themeModeProvider) == ThemeMode.dark ? 'Light mode' : 'Dark mode',
                        onPressed: () {
                          final cur = ref.read(themeModeProvider);
                          ref.read(themeModeProvider.notifier).state =
                              cur == ThemeMode.dark ? ThemeMode.light : ThemeMode.dark;
                        },
                        icon: Icon(
                          ref.watch(themeModeProvider) == ThemeMode.dark
                              ? Icons.light_mode_outlined
                              : Icons.dark_mode_outlined,
                        ),
                      ),
                      IconButton(
                        tooltip: 'Sign out',
                        onPressed: () => _logout(context, ref),
                        icon: const Icon(Icons.logout),
                      ),
                    ],
                  ),
                ),
              ),
            ),
            destinations: railDestinations,
          ),
          const VerticalDivider(width: 1),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                topBar(),
                Expanded(child: child),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

// ─── Dashboard ───────────────────────────────────────────────────────────────

class DashboardPage extends ConsumerStatefulWidget {
  const DashboardPage({super.key});
  @override
  ConsumerState<DashboardPage> createState() => _DashboardPageState();
}

class _DashboardPageState extends ConsumerState<DashboardPage> {
  Map<String, dynamic>? data;
  String? err;
  bool loading = true;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Map<String, dynamic> _demoStats() => {
        'active_loans': 128,
        'total_disbursed': 2450000,
        'total_collected': 1980400,
        'default_rate': 0.042,
        'pending_kyc': 17,
        'pending_loans': 9,
        'overdue_loans': 6,
        'users': 842,
      };

  Future<void> _load() async {
    setState(() {
      loading = true;
      err = null;
    });
    final session = ref.read(sessionProvider);
    if (session?.demoMode == true) {
      setState(() {
        data = _demoStats();
        loading = false;
      });
      return;
    }
    try {
      final res = await ref.read(dioProvider).get('/admin/dashboard');
      final raw = res.data;
      final map = raw is Map && raw['data'] is Map
          ? Map<String, dynamic>.from(raw['data'] as Map)
          : Map<String, dynamic>.from(raw as Map);
      setState(() {
        data = map;
        loading = false;
      });
    } catch (e) {
      setState(() {
        err = e.toString();
        loading = false;
      });
    }
  }

  String _money(dynamic v) {
    final n = double.tryParse('$v') ?? 0;
    return NumberFormat.currency(symbol: 'KES ', decimalDigits: 0).format(n);
  }

  String _pct(dynamic v) {
    final n = double.tryParse('$v') ?? 0;
    return '${(n * 100).toStringAsFixed(1)}%';
  }

  @override
  Widget build(BuildContext context) {
    return OpsPage(
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Row(children: [
          Text('Portfolio', style: Theme.of(context).textTheme.headlineSmall?.copyWith(fontWeight: FontWeight.bold)),
          const Spacer(),
          IconButton(onPressed: _load, icon: const Icon(Icons.refresh)),
        ]),
        const SizedBox(height: 8),
        Text('Live book metrics for underwriting decisions',
            style: TextStyle(color: Colors.grey.shade600)),
        const SizedBox(height: 24),
        if (loading)
          const Center(child: Padding(padding: EdgeInsets.all(48), child: CircularProgressIndicator()))
        else if (err != null)
          Padding(
            padding: const EdgeInsets.all(32),
            child: Text(
              'Unable to load dashboard: $err — Admin JWT + Postgres required, or use Demo Mode.',
              style: const TextStyle(color: Colors.red),
              textAlign: TextAlign.center,
            ),
          )
        else
          Wrap(spacing: 16, runSpacing: 16, children: [
              _metric('Active loans', '${data!['active_loans'] ?? '—'}', Icons.payments),
              _metric('Disbursed', _money(data!['total_disbursed']), Icons.trending_up),
              _metric('Collected', _money(data!['total_collected']), Icons.savings),
              _metric('Default rate', _pct(data!['default_rate']), Icons.warning_amber),
              _metric('Pending loans', '${data!['pending_loans'] ?? '—'}', Icons.hourglass_top),
              _metric('Pending KYC', '${data!['pending_kyc'] ?? '—'}', Icons.badge_outlined),
              _metric('Overdue', '${data!['overdue_loans'] ?? '—'}', Icons.schedule),
              _metric('Active users', '${data!['users'] ?? '—'}', Icons.people_outline),
            ]),

      ]),
    );
  }

  Widget _metric(String title, String value, IconData icon) {
    final cs = Theme.of(context).colorScheme;
    final isDark = Theme.of(context).brightness == Brightness.dark;
    return SizedBox(
      width: 220,
      child: Card(
        elevation: 0,
        color: isDark ? cs.surfaceContainerHighest : Colors.grey.shade50,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(12),
          side: BorderSide(color: isDark ? cs.outline.withOpacity(0.3) : Colors.grey.shade200),
        ),
        child: Padding(
          padding: const EdgeInsets.all(20),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Icon(icon, color: cs.primary, size: 22),
            const SizedBox(height: 12),
            Text(title, style: TextStyle(color: cs.onSurface.withOpacity(0.65), fontSize: 13)),
            const SizedBox(height: 6),
            Text(value, style: TextStyle(fontSize: 24, fontWeight: FontWeight.bold, color: cs.onSurface)),
          ]),
        ),
      ),
    );
  }
}

// ─── Loan queue ───────────────────────────────────────────────────────────────

class LoanQueuePage extends ConsumerStatefulWidget {
  const LoanQueuePage({super.key});
  @override
  ConsumerState<LoanQueuePage> createState() => _LoanQueuePageState();
}

class _LoanQueuePageState extends ConsumerState<LoanQueuePage> {
  List<Map<String, dynamic>> loans = [];
  String statusFilter = 'pending';
  String? err;
  bool loading = true;
  String? busyId;

  List<Map<String, dynamic>> _demoLoans() => [
        {
          'id': '11111111-1111-1111-1111-111111111101',
          'amount': 8500,
          'total_repayment': 9350,
          'duration_days': 30,
          'status': 'pending',
          'purpose': 'School fees',
          'borrower_name': 'Amina Wanjiku',
          'borrower_phone': '254712000001',
          'borrower_kyc': 'pending',
          'created_at': DateTime.now().subtract(const Duration(hours: 3)).toIso8601String(),
        },
        {
          'id': '11111111-1111-1111-1111-111111111102',
          'amount': 15000,
          'total_repayment': 16800,
          'duration_days': 30,
          'status': 'pending',
          'purpose': 'Inventory restock',
          'borrower_name': 'Brian Otieno',
          'borrower_phone': '254722000002',
          'borrower_kyc': 'verified',
          'created_at': DateTime.now().subtract(const Duration(hours: 8)).toIso8601String(),
        },
        {
          'id': '11111111-1111-1111-1111-111111111103',
          'amount': 5000,
          'total_repayment': 5400,
          'duration_days': 30,
          'status': 'pending',
          'purpose': 'Medical',
          'borrower_name': 'Faith Njeri',
          'borrower_phone': '254733000003',
          'borrower_kyc': 'submitted',
          'created_at': DateTime.now().subtract(const Duration(days: 1)).toIso8601String(),
        },
      ];

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      loading = true;
      err = null;
    });
    final session = ref.read(sessionProvider);
    if (session?.demoMode == true) {
      setState(() {
        loans = _demoLoans().where((l) => l['status'] == statusFilter || statusFilter == 'all').toList();
        loading = false;
      });
      return;
    }
    try {
      final q = statusFilter == 'all' ? '' : statusFilter;
      final res = await ref.read(dioProvider).get('/admin/loans', queryParameters: {
        if (q.isNotEmpty) 'status': q,
        'limit': 50,
      });
      final raw = res.data;
      final data = raw is Map && raw['data'] is Map ? raw['data'] as Map : raw as Map;
      final list = data['loans'];
      final parsed = <Map<String, dynamic>>[];
      if (list is List) {
        for (final item in list) {
          if (item is Map) parsed.add(Map<String, dynamic>.from(item));
        }
      }
      setState(() {
        loans = parsed;
        loading = false;
      });
    } catch (e) {
      setState(() {
        err = e.toString();
        loading = false;
      });
    }
  }

  Future<void> _approve(Map<String, dynamic> loan) async {
    final id = loan['id']?.toString() ?? '';
    final session = ref.read(sessionProvider);
    setState(() => busyId = id);
    try {
      if (session?.demoMode == true) {
        setState(() {
          loans = loans.where((l) => l['id'] != id).toList();
        });
        _toast('Approved (demo)');
      } else {
        await ref.read(dioProvider).post('/admin/loans/$id/approve');
        _toast('Loan approved');
        await _load();
      }
    } catch (e) {
      _toast('Approve failed: $e', error: true);
    } finally {
      if (mounted) setState(() => busyId = null);
    }
  }

  Future<void> _reject(Map<String, dynamic> loan) async {
    final id = loan['id']?.toString() ?? '';
    final reasonCtrl = TextEditingController(text: 'Does not meet underwriting criteria');
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Reject application'),
        content: TextField(
          controller: reasonCtrl,
          decoration: const InputDecoration(
            labelText: 'Reason (required for audit)',
            border: OutlineInputBorder(),
          ),
          maxLines: 3,
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Cancel')),
          FilledButton(
            style: FilledButton.styleFrom(backgroundColor: Colors.red.shade700),
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Reject'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    final session = ref.read(sessionProvider);
    setState(() => busyId = id);
    try {
      if (session?.demoMode == true) {
        setState(() {
          loans = loans.where((l) => l['id'] != id).toList();
        });
        _toast('Rejected (demo)');
      } else {
        await ref.read(dioProvider).post('/admin/loans/$id/reject', data: {
          'reason': reasonCtrl.text.trim(),
        });
        _toast('Loan rejected');
        await _load();
      }
    } catch (e) {
      _toast('Reject failed: $e', error: true);
    } finally {
      if (mounted) setState(() => busyId = null);
    }
  }

  Future<void> _disburse(Map<String, dynamic> loan) async {
    final id = loan['id']?.toString() ?? '';
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Disburse loan'),
        content: Text(
          'Send M-Pesa B2C for ${_kes(loan['amount'])} to '
          '${loan['borrower_phone'] ?? 'borrower'}?\n\n'
          'This cannot be undone from the UI.',
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Cancel')),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Disburse'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    final session = ref.read(sessionProvider);
    setState(() => busyId = id);
    try {
      if (session?.demoMode == true) {
        setState(() {
          loans = loans.map((l) {
            if (l['id'] == id) return {...l, 'status': 'disbursed'};
            return l;
          }).toList();
        });
        _toast('Disbursed (demo)');
      } else {
        await ref.read(dioProvider).post('/admin/loans/$id/disburse');
        _toast('Disbursement initiated');
        await _load();
      }
    } catch (e) {
      _toast('Disburse failed: $e', error: true);
    } finally {
      if (mounted) setState(() => busyId = null);
    }
  }

  Future<void> _remind(Map<String, dynamic> loan) async {
    final id = loan['id']?.toString() ?? '';
    final phone = loan['borrower_phone']?.toString() ?? '';
    final name = loan['borrower_name']?.toString() ?? 'borrower';
    final customCtrl = TextEditingController();
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('SMS payment reminder'),
        content: SizedBox(
          width: 400,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('Send SMS to $name ($phone). Leave blank for the default ZENI template.'),
              const SizedBox(height: 12),
              TextField(
                controller: customCtrl,
                decoration: const InputDecoration(
                  labelText: 'Custom message (optional)',
                  border: OutlineInputBorder(),
                ),
                maxLines: 3,
              ),
            ],
          ),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Cancel')),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Send SMS'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    final session = ref.read(sessionProvider);
    setState(() => busyId = id);
    try {
      if (session?.demoMode == true) {
        _toast('Reminder sent to $phone (demo)');
      } else {
        await ref.read(dioProvider).post('/admin/loans/$id/remind', data: {
          'message': customCtrl.text.trim(),
        });
        _toast('Reminder SMS sent to $phone');
      }
    } catch (e) {
      _toast('Reminder failed: $e', error: true);
    } finally {
      if (mounted) setState(() => busyId = null);
    }
  }

  /// Opens the device/phone dialer with the borrower's number (click-to-call).
  /// Full in-browser VoIP would need Africa's Talking Voice / Twilio — not wired yet.
  Future<void> _callBorrower(Map<String, dynamic> loan) async {
    final raw = loan['borrower_phone']?.toString() ?? '';
    final digits = raw.replaceAll(RegExp(r'[^0-9+]'), '');
    if (digits.isEmpty) {
      _toast('No phone number on this loan', error: true);
      return;
    }
    final uri = Uri(scheme: 'tel', path: digits);
    try {
      final ok = await launchUrl(uri, mode: LaunchMode.externalApplication);
      if (!ok) {
        _toast('Could not open dialer for $digits', error: true);
      }
    } catch (e) {
      _toast('Call failed: $e', error: true);
    }
  }

  void _toast(String msg, {bool error = false}) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(
      content: Text(msg),
      backgroundColor: error ? Colors.red.shade700 : const Color(0xFF01579B),
    ));
  }

  String _kes(dynamic v) {
    final n = double.tryParse('$v') ?? 0;
    return NumberFormat.currency(symbol: 'KES ', decimalDigits: 0).format(n);
  }

  Widget _actionsFor(Map<String, dynamic> l, bool canApprove, bool canDisburse, bool busy) {
    final status = l['status']?.toString() ?? '';
    final canRemind = status == 'active' || status == 'overdue' || status == 'approved';
    final hasPhone = (l['borrower_phone']?.toString() ?? '').trim().isNotEmpty;

    Widget callBtn() => IconButton(
          tooltip: 'Call borrower',
          onPressed: busy || !hasPhone ? null : () => _callBorrower(l),
          icon: const Icon(Icons.phone_outlined, size: 20),
        );

    if (status == 'pending' && canApprove) {
      return Row(mainAxisSize: MainAxisSize.min, children: [
        callBtn(),
        FilledButton(
          onPressed: busy ? null : () => _approve(l),
          child: busy
              ? const SizedBox(
                  width: 14,
                  height: 14,
                  child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                )
              : const Text('Approve'),
        ),
        const SizedBox(width: 8),
        OutlinedButton(
          onPressed: busy ? null : () => _reject(l),
          style: OutlinedButton.styleFrom(foregroundColor: Colors.red.shade700),
          child: const Text('Reject'),
        ),
      ]);
    }
    if ((status == 'approved' || status == 'pending_disbursement' || status == 'disbursement_pending') && canDisburse) {
      return Row(mainAxisSize: MainAxisSize.min, children: [
        callBtn(),
        if (canRemind) ...[
          OutlinedButton.icon(
            onPressed: busy ? null : () => _remind(l),
            icon: const Icon(Icons.sms_outlined, size: 16),
            label: const Text('Remind'),
          ),
          const SizedBox(width: 8),
        ],
        FilledButton.tonal(
          onPressed: busy ? null : () => _disburse(l),
          child: busy
              ? const SizedBox(
                  width: 14,
                  height: 14,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : const Text('Disburse'),
        ),
      ]);
    }
    if (canRemind) {
      return Row(mainAxisSize: MainAxisSize.min, children: [
        callBtn(),
        OutlinedButton.icon(
          onPressed: busy ? null : () => _remind(l),
          icon: const Icon(Icons.sms_outlined, size: 16),
          label: const Text('Remind SMS'),
        ),
      ]);
    }
    if (hasPhone) {
      return callBtn();
    }
    return const Text('—');
  }

  @override
  Widget build(BuildContext context) {
    final session = ref.watch(sessionProvider);
    final canApprove = session?.canApprove == true;
    final canDisburse = session?.canDisburse == true;

    return Padding(
      padding: const EdgeInsets.all(24),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Wrap(
          spacing: 12,
          runSpacing: 12,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
          Text('Underwriting queue',
              style: Theme.of(context).textTheme.headlineSmall?.copyWith(fontWeight: FontWeight.bold)),
          SegmentedButton<String>(
            segments: const [
              ButtonSegment(value: 'pending', label: Text('Pending')),
              ButtonSegment(value: 'approved', label: Text('Approved')),
              ButtonSegment(value: 'active', label: Text('Active')),
              ButtonSegment(value: 'overdue', label: Text('Overdue')),
              ButtonSegment(value: 'rejected', label: Text('Rejected')),
              ButtonSegment(value: 'all', label: Text('All')),
            ],
            selected: {statusFilter},
            onSelectionChanged: (s) {
              setState(() => statusFilter = s.first);
              _load();
            },
          ),
          const SizedBox(width: 8),
          IconButton(onPressed: _load, icon: const Icon(Icons.refresh)),
        ]),
        const SizedBox(height: 8),
        Text('Review applications · approve / reject / disburse (admin)',
            style: TextStyle(color: Colors.grey.shade600)),
        const SizedBox(height: 16),
        if (loading)
          const Expanded(child: Center(child: CircularProgressIndicator()))
        else if (err != null)
          Expanded(child: Center(child: Text(err!, style: const TextStyle(color: Colors.red))))
        else if (loans.isEmpty)
          const Expanded(child: Center(child: Text('No loans in this queue')))
        else
          Expanded(
            child: Card(
              clipBehavior: Clip.antiAlias,
              child: SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: SingleChildScrollView(
                  child: DataTable(
                    headingRowColor: WidgetStatePropertyAll(Colors.grey.shade100),
                    columns: const [
                      DataColumn(label: Text('Borrower')),
                      DataColumn(label: Text('Phone')),
                      DataColumn(label: Text('Amount')),
                      DataColumn(label: Text('Repay')),
                      DataColumn(label: Text('KYC')),
                      DataColumn(label: Text('Purpose')),
                      DataColumn(label: Text('Status')),
                      DataColumn(label: Text('Actions')),
                    ],
                    rows: loans.map((l) {
                      final id = l['id']?.toString() ?? '';
                      final busy = busyId == id;
                      final status = l['status']?.toString() ?? '';
                      return DataRow(cells: [
                        DataCell(Text(l['borrower_name']?.toString() ?? '—')),
                        DataCell(Text(l['borrower_phone']?.toString() ?? '—')),
                        DataCell(Text(_kes(l['amount']))),
                        DataCell(Text(_kes(l['total_repayment']))),
                        DataCell(_kycChip(l['borrower_kyc']?.toString() ?? '—')),
                        DataCell(SizedBox(
                          width: 140,
                          child: Text(l['purpose']?.toString() ?? '—', overflow: TextOverflow.ellipsis),
                        )),
                        DataCell(Text(status)),
                        DataCell(_actionsFor(l, canApprove, canDisburse, busy)),
                      ]);
                    }).toList(),
                  ),
                ),
              ),
            ),
          ),
      ]),
    );
  }

  Widget _kycChip(String status) {
    Color bg = Colors.grey.shade200;
    if (status == 'verified' || status == 'approved') bg = Colors.green.shade100;
    if (status == 'pending' || status == 'submitted') bg = Colors.orange.shade100;
    if (status == 'rejected') bg = Colors.red.shade100;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
      decoration: BoxDecoration(color: bg, borderRadius: BorderRadius.circular(8)),
      child: Text(status, style: const TextStyle(fontSize: 12)),
    );
  }
}


// ─── Borrowers / Contacts ─────────────────────────────────────────────────────

class BorrowersPage extends ConsumerStatefulWidget {
  const BorrowersPage({super.key});
  @override
  ConsumerState<BorrowersPage> createState() => _BorrowersPageState();
}

class _BorrowersPageState extends ConsumerState<BorrowersPage> {
  final _hScroll = ScrollController();
  final _vScroll = ScrollController();

  @override
  void dispose() {
    _hScroll.dispose();
    _vScroll.dispose();
    super.dispose();
  }

  List<Map<String, dynamic>> rows = [];
  String filter = 'active';
  String? err;
  bool loading = true;
  String? busyId;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      loading = true;
      err = null;
    });
    final session = ref.read(sessionProvider);
    if (session?.demoMode == true) {
      setState(() {
        rows = [
          {
            'id': 'b1',
            'first_name': 'Jane',
            'last_name': 'Wanjiku',
            'phone': '254712345678',
            'email': 'jane@example.com',
            'kyc_status': 'verified',
            'is_active': true,
            'active_loans': 1,
            'overdue_loans': 0,
            'pending_loans': 0,
            'latest_loan_status': 'active',
          },
          {
            'id': 'b2',
            'first_name': 'Peter',
            'last_name': 'Otieno',
            'phone': '254798765432',
            'email': '',
            'kyc_status': 'submitted',
            'is_active': true,
            'active_loans': 0,
            'overdue_loans': 1,
            'pending_loans': 0,
            'latest_loan_status': 'overdue',
          },
          {
            'id': 'b3',
            'first_name': 'Mary',
            'last_name': 'Achieng',
            'phone': '254701112233',
            'email': 'mary@example.com',
            'kyc_status': 'pending',
            'is_active': true,
            'active_loans': 0,
            'overdue_loans': 0,
            'pending_loans': 1,
            'latest_loan_status': 'pending',
          },
        ];
        if (filter == 'pending_kyc') {
          rows = rows.where((r) => ['pending', 'submitted', 'not_submitted'].contains(r['kyc_status'])).toList();
        } else if (filter == 'overdue') {
          rows = rows.where((r) => (r['overdue_loans'] as int) > 0).toList();
        } else if (filter == 'active_loans') {
          rows = rows.where((r) => (r['active_loans'] as int) > 0).toList();
        } else if (filter == 'pending_loans') {
          rows = rows.where((r) => (r['pending_loans'] as int) > 0).toList();
        }
        loading = false;
      });
      return;
    }
    try {
      final res = await ref.read(dioProvider).get('/admin/borrowers', queryParameters: {
        'filter': filter,
        'limit': 200,
      });
      final raw = res.data;
      final data = raw is Map && raw['data'] is Map ? raw['data'] : raw;
      final list = (data is Map ? data['borrowers'] : null) as List? ?? [];
      setState(() {
        rows = list.map((e) => Map<String, dynamic>.from(e as Map)).toList();
        loading = false;
      });
    } catch (e) {
      setState(() {
        err = e.toString();
        loading = false;
      });
    }
  }

  Future<void> _call(Map<String, dynamic> b) async {
    final raw = b['phone']?.toString() ?? '';
    final digits = raw.replaceAll(RegExp(r'[^0-9+]'), '');
    if (digits.isEmpty) return;
    final uri = Uri(scheme: 'tel', path: digits);
    try {
      await launchUrl(uri, mode: LaunchMode.externalApplication);
    } catch (e) {
      _toast('Call failed: $e', error: true);
    }
  }

  Future<void> _remindFromContact(Map<String, dynamic> b) async {
    final loanId = b['latest_loan_id']?.toString() ?? '';
    final phone = b['phone']?.toString() ?? '';
    final name = '${b['first_name'] ?? ''} ${b['last_name'] ?? ''}'.trim();
    if (loanId.isEmpty) {
      _toast('No loan on file to attach a reminder to', error: true);
      return;
    }
    final session = ref.read(sessionProvider);
    setState(() => busyId = b['id']?.toString());
    try {
      if (session?.demoMode == true) {
        _toast('Reminder sent to $phone (demo)');
      } else {
        await ref.read(dioProvider).post('/admin/loans/$loanId/remind', data: {'message': ''});
        _toast('Reminder SMS sent to $name');
      }
    } catch (e) {
      _toast('Reminder failed: $e', error: true);
    } finally {
      if (mounted) setState(() => busyId = null);
    }
  }

  
  Future<void> _closeAccount(Map<String, dynamic> b) async {
    final id = b['id']?.toString() ?? '';
    final reasonCtrl = TextEditingController();
    String status = 'suspended';
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Close / suspend account'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text('Use during fraud investigation or maintenance. User cannot login or borrow.'),
            const SizedBox(height: 12),
            DropdownButtonFormField<String>(
              value: status,
              items: const [
                DropdownMenuItem(value: 'suspended', child: Text('Suspend (temporary)')),
                DropdownMenuItem(value: 'closed', child: Text('Close (investigation)')),
              ],
              onChanged: (v) => status = v ?? 'suspended',
              decoration: const InputDecoration(labelText: 'Action', border: OutlineInputBorder()),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: reasonCtrl,
              decoration: const InputDecoration(
                labelText: 'Reason (required for audit)',
                border: OutlineInputBorder(),
              ),
              maxLines: 2,
            ),
          ],
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Cancel')),
          FilledButton(
            style: FilledButton.styleFrom(backgroundColor: Colors.red.shade700),
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Confirm'),
          ),
        ],
      ),
    );
    if (ok != true || reasonCtrl.text.trim().isEmpty) return;
    final session = ref.read(sessionProvider);
    setState(() => busyId = id);
    try {
      if (session?.demoMode == true) {
        _toast('Account $status (demo)');
      } else {
        await ref.read(dioProvider).post('/admin/users/$id/close', data: {
          'status': status,
          'reason': reasonCtrl.text.trim(),
        });
        _toast('Account $status');
        await _load();
      }
    } catch (e) {
      _toast('Close failed: $e', error: true);
    } finally {
      if (mounted) setState(() => busyId = null);
    }
  }

  Future<void> _reopenAccount(Map<String, dynamic> b) async {
    final id = b['id']?.toString() ?? '';
    final session = ref.read(sessionProvider);
    setState(() => busyId = id);
    try {
      if (session?.demoMode == true) {
        _toast('Account reopened (demo)');
      } else {
        await ref.read(dioProvider).post('/admin/users/$id/reopen');
        _toast('Account reopened');
        await _load();
      }
    } catch (e) {
      _toast('Reopen failed: $e', error: true);
    } finally {
      if (mounted) setState(() => busyId = null);
    }
  }

void _toast(String msg, {bool error = false}) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(
      content: Text(msg),
      backgroundColor: error ? Colors.red.shade700 : const Color(0xFF01579B),
    ));
  }

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.all(24),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Wrap(
          spacing: 12,
          runSpacing: 12,
          crossAxisAlignment: WrapCrossAlignment.center,
          children: [
          Text('Borrowers & contacts',
              style: Theme.of(context).textTheme.headlineSmall?.copyWith(fontWeight: FontWeight.bold)),
          SegmentedButton<String>(
            segments: const [
              ButtonSegment(value: 'active', label: Text('Active users')),
              ButtonSegment(value: 'pending_kyc', label: Text('Pending KYC')),
              ButtonSegment(value: 'pending_loans', label: Text('Pending loans')),
              ButtonSegment(value: 'active_loans', label: Text('Active loans')),
              ButtonSegment(value: 'overdue', label: Text('Overdue')),
              ButtonSegment(value: 'all', label: Text('All')),
            ],
            selected: {filter},
            onSelectionChanged: (s) {
              setState(() => filter = s.first);
              _load();
            },
          ),
        ]),
        const SizedBox(height: 8),
        Text(
          'Name, phone, KYC and loan status — call or SMS from here.',
          style: TextStyle(color: Colors.grey.shade600),
        ),
        const SizedBox(height: 16),
        if (loading)
          const Expanded(child: Center(child: CircularProgressIndicator()))
        else if (err != null)
          Expanded(child: Center(child: Text(err!, style: const TextStyle(color: Colors.red))))
        else if (rows.isEmpty)
          const Expanded(child: Center(child: Text('No borrowers in this filter')))
        else
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Padding(
                  padding: const EdgeInsets.only(bottom: 8),
                  child: Text(
                    'Tip: scroll sideways with Shift + mouse wheel, or drag the bottom scrollbar to reach Call / Close.',
                    style: TextStyle(color: Colors.grey.shade600, fontSize: 12),
                  ),
                ),
                Expanded(
                  child: Card(
                    clipBehavior: Clip.antiAlias,
                    child: ScrollConfiguration(
                      behavior: ZeniScrollBehavior(),
                      child: Scrollbar(
                        controller: _hScroll,
                        thumbVisibility: true,
                        trackVisibility: true,
                        interactive: true,
                        scrollbarOrientation: ScrollbarOrientation.bottom,
                        child: SingleChildScrollView(
                          controller: _hScroll,
                          scrollDirection: Axis.horizontal,
                          physics: const AlwaysScrollableScrollPhysics(),
                          child: Scrollbar(
                            controller: _vScroll,
                            thumbVisibility: true,
                            trackVisibility: true,
                            interactive: true,
                            child: SingleChildScrollView(
                              controller: _vScroll,
                              physics: const AlwaysScrollableScrollPhysics(),
                              child: DataTable(
                    headingRowColor: WidgetStatePropertyAll(Colors.grey.shade100),
                    columns: const [
                      DataColumn(label: Text('Name')),
                      DataColumn(label: Text('Phone')),
                      DataColumn(label: Text('Email')),
                      DataColumn(label: Text('KYC')),
                      DataColumn(label: Text('Active')),
                      DataColumn(label: Text('Overdue')),
                      DataColumn(label: Text('Pending')),
                      DataColumn(label: Text('Latest loan')),
                      DataColumn(label: Text('Contact')),
                    ],
                    rows: rows.map((b) {
                      final id = b['id']?.toString() ?? '';
                      final busy = busyId == id;
                      final name = '${b['first_name'] ?? ''} ${b['last_name'] ?? ''}'.trim();
                      final canRemind = (b['active_loans'] as num? ?? 0) > 0 ||
                          (b['overdue_loans'] as num? ?? 0) > 0 ||
                          (b['latest_loan_status']?.toString() == 'approved');
                      return DataRow(cells: [
                        DataCell(Text(name.isEmpty ? '—' : name)),
                        DataCell(Text(b['phone']?.toString() ?? '—')),
                        DataCell(Text(b['email']?.toString()?.isNotEmpty == true ? b['email'].toString() : '—')),
                        DataCell(Text(b['kyc_status']?.toString() ?? '—')),
                        DataCell(Text('${b['active_loans'] ?? 0}')),
                        DataCell(Text('${b['overdue_loans'] ?? 0}')),
                        DataCell(Text('${b['pending_loans'] ?? 0}')),
                        DataCell(Text(b['latest_loan_status']?.toString() ?? '—')),
                        DataCell(Row(mainAxisSize: MainAxisSize.min, children: [
                          IconButton(
                            tooltip: 'Call',
                            onPressed: busy ? null : () => _call(b),
                            icon: const Icon(Icons.phone_outlined, size: 20),
                          ),
                          if (canRemind)
                            TextButton.icon(
                              onPressed: busy ? null : () => _remindFromContact(b),
                              icon: const Icon(Icons.sms_outlined, size: 16),
                              label: const Text('SMS'),
                            ),
                          IconButton(
                            tooltip: 'Suspend / close account',
                            onPressed: busy ? null : () => _closeAccount(b),
                            icon: Icon(Icons.block, size: 20, color: Colors.red.shade700),
                          ),
                          IconButton(
                            tooltip: 'Reopen account',
                            onPressed: busy ? null : () => _reopenAccount(b),
                            icon: const Icon(Icons.lock_open, size: 20),
                          ),
                        ])),
                      ]);
                    }).toList(),
                  ),
                            ),
                          ),
                        ),
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
      ]),
    );
  }
}

// ─── Health ──────────────────────────────────────────────────────────────────

class HealthPage extends ConsumerStatefulWidget {
  const HealthPage({super.key});
  @override
  ConsumerState<HealthPage> createState() => _HealthPageState();
}

class _HealthPageState extends ConsumerState<HealthPage> {
  String? body;
  String? err;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    final session = ref.read(sessionProvider);
    if (session?.demoMode == true) {
      setState(() => body = '{"status":"healthy","version":"1.0.0","mode":"demo"}');
      return;
    }
    try {
      final res = await ref.read(dioProvider).get('/admin/health');
      setState(() => body = res.data.toString());
    } catch (e) {
      setState(() => err = e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.all(24),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Text('API health', style: Theme.of(context).textTheme.headlineSmall?.copyWith(fontWeight: FontWeight.bold)),
        const SizedBox(height: 16),
        if (err != null)
          Text(err!, style: const TextStyle(color: Colors.red))
        else if (body == null)
          const CircularProgressIndicator()
        else
          Card(
            child: Padding(
              padding: const EdgeInsets.all(20),
              child: SelectableText(body!, style: const TextStyle(fontFamily: 'monospace')),
            ),
          ),
        const SizedBox(height: 16),
        FilledButton.tonal(onPressed: _load, child: const Text('Refresh')),
      ]),
    );
  }
}


// ─── Ledger (transaction book) ───────────────────────────────────────────────

class LedgerPage extends ConsumerStatefulWidget {
  const LedgerPage({super.key});
  @override
  ConsumerState<LedgerPage> createState() => _LedgerPageState();
}

class _LedgerPageState extends ConsumerState<LedgerPage> {
  bool loading = true;
  String? error;
  List<Map<String, dynamic>> rows = [];
  String query = '';

  /// 520 unique borrowers × mixed transaction types for ledger stress testing.
  List<Map<String, dynamic>> _demoRows() {
    final now = DateTime.now();
    const firstNames = [
      'Amina', 'Brian', 'Faith', 'Grace', 'Hassan', 'Ian', 'Joyce', 'Kevin',
      'Linda', 'Moses', 'Nancy', 'Oscar', 'Pauline', 'Quinn', 'Rose', 'Samuel',
      'Tina', 'Victor', 'Winnie', 'Yvonne', 'Daniel', 'Esther', 'Felix', 'George',
      'Helen', 'Irene', 'Joseph', 'Lucy', 'Mark', 'Nora', 'Peter', 'Ruth',
    ];
    const lastNames = [
      'Wanjiku', 'Otieno', 'Njeri', 'Kamau', 'Mwangi', 'Achieng', 'Kipchoge',
      'Mutua', 'Cherono', 'Omondi', 'Wambui', 'Kariuki', 'Nyambura', 'Odhiambo',
      'Chebet', 'Maina', 'Wekesa', 'Barasa', 'Muthoni', 'Kiprop',
    ];
    const types = ['repayment', 'disbursement', 'fee', 'reversal', 'adjustment'];
    const statuses = ['completed', 'completed', 'completed', 'pending', 'failed'];
    const methods = ['mpesa_stk', 'mpesa_b2c', 'mpesa_c2b', 'manual'];
    const purposes = [
      'M-Pesa STK repayment',
      'Loan disbursement',
      'Partial repayment',
      'Facility fee',
      'Full settlement',
      'Late fee',
      'Manual adjustment',
      'Reversal after failed STK',
    ];

    final out = <Map<String, dynamic>>[];
    // ≥500 unique users; 1–2 txs each → ~700+ ledger rows
    for (var i = 1; i <= 520; i++) {
      final fn = firstNames[i % firstNames.length];
      final ln = lastNames[(i * 3) % lastNames.length];
      final name = '$fn $ln';
      final phone = '2547${(10000000 + i).toString().padLeft(8, '0')}';
      final loanId = 'loan-${1000 + i}';
      final type = types[i % types.length];
      final status = statuses[i % statuses.length];
      final method = type == 'disbursement' ? 'mpesa_b2c' : methods[i % methods.length];
      final amount = (500 + (i * 137) % 49500).toDouble();
      final hoursAgo = (i * 5) % (24 * 90); // spread over ~90 days
      final created = now.subtract(Duration(hours: hoursAgo, minutes: i % 60));

      out.add({
        'id': 'demo-tx-${i.toString().padLeft(6, '0')}',
        'type': type,
        'status': status,
        'amount': amount,
        'payment_method': method,
        'mpesa_receipt': status == 'completed' ? 'RKL${(100000 + i)}' : '',
        'borrower_name': name,
        'borrower_phone': phone,
        'reference': '${type.toUpperCase().substring(0, 3)}-${80000 + i}',
        'loan_id': loanId,
        'description': purposes[i % purposes.length],
        'created_at': created.toIso8601String(),
        'pdf_path': status == 'completed' ? 'demo' : '',
        'user_id': 'user-${i.toString().padLeft(5, '0')}',
      });

      // Second row for every 3rd user: paired disbursement/repayment
      if (i % 3 == 0) {
        out.add({
          'id': 'demo-tx-${i.toString().padLeft(6, '0')}-b',
          'type': type == 'disbursement' ? 'repayment' : 'disbursement',
          'status': 'completed',
          'amount': (amount * 0.4).clamp(500, 20000),
          'payment_method': type == 'disbursement' ? 'mpesa_stk' : 'mpesa_b2c',
          'mpesa_receipt': 'RKL${(200000 + i)}',
          'borrower_name': name,
          'borrower_phone': phone,
          'reference': 'PAIR-${80000 + i}',
          'loan_id': loanId,
          'description': type == 'disbursement' ? 'Follow-up repayment' : 'Initial disbursement',
          'created_at': created.subtract(const Duration(days: 2)).toIso8601String(),
          'pdf_path': 'demo',
          'user_id': 'user-${i.toString().padLeft(5, '0')}',
        });
      }
    }
    // Newest first
    out.sort((a, b) => '${b['created_at']}'.compareTo('${a['created_at']}'));
    return out;
  }

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    final session = ref.read(sessionProvider);
    setState(() {
      loading = true;
      error = null;
    });
    try {
      if (session?.demoMode == true) {
        await Future<void>.delayed(const Duration(milliseconds: 250));
        rows = _demoRows();
      } else {
        final res = await ref.read(dioProvider).get('/admin/transactions', queryParameters: {'limit': 1000});
        final data = res.data is Map ? res.data['data'] ?? res.data : res.data;
        final list = data is Map ? (data['transactions'] ?? data['items'] ?? []) : data;
        rows = (list as List).map((e) => Map<String, dynamic>.from(e as Map)).toList();
        if (rows.isEmpty) {
          // Show labelled samples so the page is never blank while book is empty
          rows = _demoRows().map((e) {
            final m = Map<String, dynamic>.from(e);
            m['description'] = '[sample] ${m['description']}';
            return m;
          }).toList();
          error = 'No live transactions yet — showing sample rows until payments post.';
        }
      }
    } catch (e) {
      rows = _demoRows();
      error = 'Could not load live ledger ($e). Showing sample transactions.';
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  List<Map<String, dynamic>> get filtered {
    final q = query.trim().toLowerCase();
    if (q.isEmpty) return rows;
    return rows.where((tx) {
      final blob = [
        tx['borrower_name'],
        tx['borrower_phone'],
        tx['mpesa_receipt'],
        tx['reference'],
        tx['type'],
        tx['status'],
      ].join(' ').toLowerCase();
      return blob.contains(q);
    }).toList();
  }

  Future<void> _downloadPdf(Map<String, dynamic> tx) async {
    final session = ref.read(sessionProvider);
    if (session?.demoMode == true || (tx['pdf_path']?.toString() == 'demo')) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Sample row — receipt PDFs download on live payments')),
      );
      return;
    }
    final id = tx['id']?.toString() ?? '';
    try {
      final res = await ref.read(dioProvider).get<List<int>>(
            '/admin/transactions/$id/pdf',
            options: Options(responseType: ResponseType.bytes),
          );
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Receipt ready (${res.data?.length ?? 0} bytes)')),
      );
    } catch (e) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('PDF failed: $e'), backgroundColor: Colors.red.shade700),
      );
    }
  }

  Future<void> _exportCsv() async {
    final session = ref.read(sessionProvider);
    if (session?.demoMode == true) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Demo mode — CSV export uses the live API when signed in')),
      );
      return;
    }
    try {
      final res = await ref.read(dioProvider).get<List<int>>(
            '/admin/transactions/export',
            queryParameters: {'format': 'csv', 'limit': 50000},
            options: Options(responseType: ResponseType.bytes),
          );
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('CSV export ready (${res.data?.length ?? 0} bytes)')),
      );
    } catch (e) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text('Export failed: $e'), backgroundColor: Colors.red.shade700),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final list = filtered;
    final total = list.fold<double>(0, (a, t) {
      final n = t['amount'];
      return a + (n is num ? n.toDouble() : double.tryParse('$n') ?? 0);
    });
    final theme = Theme.of(context);

    return OpsPage(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Text('Transaction ledger',
                      style: theme.textTheme.headlineSmall?.copyWith(fontWeight: FontWeight.w800)),
                  const SizedBox(height: 4),
                  Text(
                    'Full payment book for audit — scroll with mouse wheel or drag the scrollbar',
                    style: theme.textTheme.bodyMedium?.copyWith(color: Colors.grey.shade600),
                  ),
                ]),
              ),
              OutlinedButton.icon(onPressed: loading ? null : _load, icon: const Icon(Icons.refresh), label: const Text('Refresh')),
              const SizedBox(width: 8),
              if (ref.watch(sessionProvider)?.canExportLedger == true)
                FilledButton.icon(onPressed: loading ? null : _exportCsv, icon: const Icon(Icons.download), label: const Text('Export CSV'))
              else
                const Tooltip(message: 'Only admin or CEO can download the ledger', child: Text('View only — downloads restricted', style: TextStyle(fontSize: 12, color: Colors.grey))),
            ],
          ),
          const SizedBox(height: 20),
          Wrap(
            spacing: 12,
            runSpacing: 12,
            children: [
              _LedgerStat(title: 'Rows', value: '${list.length}', icon: Icons.table_rows_outlined),
              _LedgerStat(title: 'Visible total', value: 'KES ${total.toStringAsFixed(0)}', icon: Icons.payments_outlined),
              _LedgerStat(title: 'Completed', value: '${list.where((e) => e['status'] == 'completed').length}', icon: Icons.check_circle_outline),
            ],
          ),
          const SizedBox(height: 16),
          SizedBox(
            width: 360,
            child: TextField(
              decoration: InputDecoration(
                prefixIcon: const Icon(Icons.search),
                hintText: 'Search name, phone, M-Pesa, reference…',
                border: OutlineInputBorder(borderRadius: BorderRadius.circular(12)),
                isDense: true,
              ),
              onChanged: (v) => setState(() => query = v),
            ),
          ),
          if (loading) const Padding(padding: EdgeInsets.symmetric(vertical: 12), child: LinearProgressIndicator()),
          if (error != null)
            Padding(
              padding: const EdgeInsets.only(top: 12),
              child: Material(
                color: Colors.amber.shade50,
                borderRadius: BorderRadius.circular(10),
                child: Padding(
                  padding: const EdgeInsets.all(12),
                  child: Row(children: [
                    Icon(Icons.info_outline, color: Colors.amber.shade900),
                    const SizedBox(width: 8),
                    Expanded(child: Text(error!, style: TextStyle(color: Colors.amber.shade900))),
                  ]),
                ),
              ),
            ),
          const SizedBox(height: 16),
          Card(
            elevation: 0,
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(16),
              side: BorderSide(color: Colors.grey.shade200),
            ),
            clipBehavior: Clip.antiAlias,
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowColor: WidgetStatePropertyAll(Colors.grey.shade50),
                dataRowMinHeight: 56,
                dataRowMaxHeight: 64,
                columns: const [
                  DataColumn(label: Text('Date')),
                  DataColumn(label: Text('Borrower')),
                  DataColumn(label: Text('Phone')),
                  DataColumn(label: Text('Type')),
                  DataColumn(label: Text('Amount')),
                  DataColumn(label: Text('M-Pesa / Ref')),
                  DataColumn(label: Text('Status')),
                  DataColumn(label: Text('Receipt')),
                ],
                rows: [
                  for (final tx in list)
                    DataRow(cells: [
                      DataCell(Text(_fmtDate(tx['created_at']))),
                      DataCell(Text('${tx['borrower_name'] ?? '—'}', style: const TextStyle(fontWeight: FontWeight.w600))),
                      DataCell(Text('${tx['borrower_phone'] ?? '—'}')),
                      DataCell(_typeChip('${tx['type'] ?? ''}')),
                      DataCell(Text('KES ${_fmtAmt(tx['amount'])}', style: const TextStyle(fontWeight: FontWeight.w700))),
                      DataCell(Text('${tx['mpesa_receipt'] ?? tx['reference'] ?? '—'}')),
                      DataCell(_statusChip('${tx['status'] ?? ''}')),
                      DataCell(
                        IconButton(
                          tooltip: (ref.watch(sessionProvider)?.canExportLedger == true)
                              ? 'Download receipt PDF'
                              : 'Only admin/CEO can download',
                          icon: Icon(Icons.picture_as_pdf, color: (ref.watch(sessionProvider)?.canExportLedger == true) ? Colors.red.shade700 : Colors.grey),
                          onPressed: (ref.watch(sessionProvider)?.canExportLedger == true)
                              ? () => _downloadPdf(tx)
                              : null,
                        ),
                      ),
                    ]),
                ],
              ),
            ),
          ),
          const SizedBox(height: 24),
          Text(
            'Tip: use the mouse wheel to scroll the page, or drag the scrollbar on the right. Table scrolls sideways if needed.',
            style: theme.textTheme.bodySmall?.copyWith(color: Colors.grey.shade600),
          ),
        ],
      ),
    );
  }

  Widget _typeChip(String t) {
    final color = t == 'disbursement' ? Colors.indigo : Colors.teal;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(color: color.withOpacity(0.12), borderRadius: BorderRadius.circular(20)),
      child: Text(t.isEmpty ? '—' : t, style: TextStyle(color: color.shade800, fontSize: 12, fontWeight: FontWeight.w600)),
    );
  }

  Widget _statusChip(String s) {
    final color = s == 'completed'
        ? Colors.green
        : s == 'failed'
            ? Colors.red
            : Colors.orange;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(color: color.withOpacity(0.12), borderRadius: BorderRadius.circular(20)),
      child: Text(s.isEmpty ? '—' : s, style: TextStyle(color: color.shade800, fontSize: 12, fontWeight: FontWeight.w600)),
    );
  }

  String _fmtDate(dynamic v) {
    if (v == null) return '—';
    try {
      return DateTime.parse(v.toString()).toLocal().toString().substring(0, 16);
    } catch (_) {
      return v.toString();
    }
  }

  String _fmtAmt(dynamic v) {
    if (v is num) return v.toStringAsFixed(0);
    return v?.toString() ?? '0';
  }
}

class _LedgerStat extends StatelessWidget {
  final String title;
  final String value;
  final IconData icon;
  const _LedgerStat({required this.title, required this.value, required this.icon});

  @override
  Widget build(BuildContext context) {
    return Container(
      width: 180,
      padding: const EdgeInsets.all(16),
      decoration: BoxDecoration(
        color: Theme.of(context).cardColor,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: Colors.grey.shade200),
        boxShadow: [BoxShadow(color: Colors.black.withOpacity(0.03), blurRadius: 12, offset: const Offset(0, 4))],
      ),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Icon(icon, size: 20, color: const Color(0xFF01579B)),
        const SizedBox(height: 10),
        Text(title, style: TextStyle(color: Colors.grey.shade600, fontSize: 12)),
        const SizedBox(height: 4),
        Text(value, style: const TextStyle(fontWeight: FontWeight.w800, fontSize: 18)),
      ]),
    );
  }
}
