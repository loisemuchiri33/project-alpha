import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:google_fonts/google_fonts.dart';

import 'main.dart' show Session, sessionProvider, dioProvider;

/// Premium split-screen login with staff email OTP second factor.
class PremiumLoginPage extends ConsumerStatefulWidget {
  const PremiumLoginPage({super.key});
  @override
  ConsumerState<PremiumLoginPage> createState() => _PremiumLoginPageState();
}

class _PremiumLoginPageState extends ConsumerState<PremiumLoginPage> {
  final email = TextEditingController();
  final password = TextEditingController();
  final otp = TextEditingController();
  bool loading = false;
  bool obscure = true;
  String? error;

  /// When non-null, UI is on the email OTP step.
  String? pendingUserId;
  String? emailHint;
  int expiresIn = 120;

  Future<void> _login() async {
    setState(() {
      loading = true;
      error = null;
    });
    try {
      final dio = ref.read(dioProvider);
      final payload = <String, dynamic>{'password': password.text};
      final e = email.text.trim();
      if (e.contains('@')) {
        payload['email'] = e;
      } else if (e.isNotEmpty) {
        payload['phone'] = e;
      } else {
        setState(() {
          error = 'Enter your work email (or phone for CEO)';
          loading = false;
        });
        return;
      }

      final res = await dio.post('/auth/login', data: payload);
      final raw = res.data;
      final data = raw is Map && raw['data'] is Map ? raw['data'] as Map : raw as Map;

      // Staff second factor
      final requiresOtp = data['requires_email_otp'] == true;
      if (requiresOtp) {
        setState(() {
          pendingUserId = data['user_id']?.toString();
          emailHint = data['email_hint']?.toString() ?? 'your work email';
          expiresIn = int.tryParse('${data['expires_in'] ?? 120}') ?? 120;
          loading = false;
          error = null;
        });
        return;
      }

      await _completeSession(data);
    } catch (e) {
      setState(() => error = _friendlyError(e));
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  Future<void> _verifyOtp() async {
    final uid = pendingUserId;
    final code = otp.text.trim();
    if (uid == null || uid.isEmpty) {
      setState(() => error = 'Session expired. Sign in again.');
      return;
    }
    if (code.length < 4) {
      setState(() => error = 'Enter the 6-digit code from your email');
      return;
    }
    setState(() {
      loading = true;
      error = null;
    });
    try {
      final dio = ref.read(dioProvider);
      final res = await dio.post('/auth/staff/verify-email-otp', data: {
        'user_id': uid,
        'code': code,
      });
      final raw = res.data;
      final data = raw is Map && raw['data'] is Map ? raw['data'] as Map : raw as Map;
      await _completeSession(data);
    } catch (e) {
      setState(() => error = _friendlyError(e));
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  Future<void> _resendOtp() async {
    final uid = pendingUserId;
    if (uid == null) return;
    setState(() {
      loading = true;
      error = null;
    });
    try {
      final dio = ref.read(dioProvider);
      final res = await dio.post('/auth/staff/resend-email-otp', data: {
        'user_id': uid,
      });
      final raw = res.data;
      final data = raw is Map && raw['data'] is Map ? raw['data'] as Map : raw as Map;
      setState(() {
        expiresIn = int.tryParse('${data['expires_in'] ?? 120}') ?? 120;
        emailHint = data['email_hint']?.toString() ?? emailHint;
        error = null;
      });
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('A new code was sent to your email')),
        );
      }
    } catch (e) {
      setState(() => error = _friendlyError(e));
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  Future<void> _completeSession(Map data) async {
    final access = data['access_token']?.toString() ?? '';
    final refresh = data['refresh_token']?.toString() ?? '';
    if (access.isEmpty) {
      setState(() => error = 'Login failed — no session token');
      return;
    }
    final user = data['user'] is Map ? data['user'] as Map : {};
    final role = user['role']?.toString() ?? 'user';
    if (role != 'admin' && role != 'superadmin' && role != 'agent') {
      setState(() => error = 'This account is not staff.');
      return;
    }
    final name = '${user['first_name'] ?? ''} ${user['last_name'] ?? ''}'.trim();
    ref.read(sessionProvider.notifier).set(Session(
          accessToken: access,
          refreshToken: refresh,
          role: role,
          name: name.isEmpty ? 'Staff' : name,
          phone: user['phone']?.toString() ?? '',
        ));
    if (mounted) context.go('/app/dashboard');
  }

  String _friendlyError(Object e) {
    final s = e.toString();
    if (s.contains('429') || s.contains('too many')) {
      return 'Too many attempts. Wait and try again.';
    }
    if (s.contains('401') || s.contains('invalid')) {
      return pendingUserId != null
          ? 'Invalid or expired code. Request a new one.'
          : 'Invalid email or password.';
    }
    if (s.contains('403')) {
      return 'Access denied. Contact the CEO.';
    }
    return 'Sign-in failed. Check credentials or try again.';
  }

  void _backToPassword() {
    setState(() {
      pendingUserId = null;
      otp.clear();
      error = null;
    });
  }

  @override
  void dispose() {
    email.dispose();
    password.dispose();
    otp.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final wide = MediaQuery.sizeOf(context).width >= 900;
    final onOtp = pendingUserId != null;

    return Scaffold(
      body: Row(
        children: [
          if (wide)
            Expanded(
              flex: 5,
              child: Container(
                decoration: const BoxDecoration(
                  gradient: LinearGradient(
                    colors: [Color(0xFF013A66), Color(0xFF01579B), Color(0xFF29B6F6)],
                    begin: Alignment.topLeft,
                    end: Alignment.bottomRight,
                  ),
                ),
                padding: const EdgeInsets.all(48),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('ZENI',
                        style: GoogleFonts.inter(
                          color: Colors.white,
                          fontSize: 28,
                          fontWeight: FontWeight.w800,
                          letterSpacing: 2,
                        )),
                    const Spacer(),
                    Text(
                      onOtp ? 'Verify it\'s you' : 'Staff portal',
                      style: GoogleFonts.inter(
                        color: Colors.white,
                        fontSize: 36,
                        fontWeight: FontWeight.w700,
                        height: 1.15,
                      ),
                    ),
                    const SizedBox(height: 12),
                    Text(
                      onOtp
                          ? 'Enter the code sent to your work email.\nCodes expire in 2 minutes.'
                          : 'Secure access for underwriters & operations.\nEvery action is audited.',
                      style: TextStyle(color: Colors.white.withOpacity(0.85), fontSize: 16, height: 1.5),
                    ),
                    const SizedBox(height: 32),
                    _feature(Icons.shield_outlined, 'Email OTP on every staff sign-in'),
                    _feature(Icons.history, 'Full activity trail for the CEO'),
                    _feature(Icons.lock_outline, 'Session revoke & intrusion locks'),
                    const Spacer(),
                  ],
                ),
              ),
            ),
          Expanded(
            flex: 6,
            child: Center(
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 420),
                child: SingleChildScrollView(
                  padding: const EdgeInsets.symmetric(horizontal: 28, vertical: 40),
                  child: onOtp ? _buildOtpForm() : _buildPasswordForm(),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildPasswordForm() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('Sign in', style: GoogleFonts.inter(fontSize: 26, fontWeight: FontWeight.w700)),
        const SizedBox(height: 8),
        Text('Use your work email and password', style: TextStyle(color: Colors.grey.shade600)),
        const SizedBox(height: 28),
        if (error != null) _errorBox(error!),
        TextField(
          controller: email,
          keyboardType: TextInputType.emailAddress,
          style: _fieldText,
          cursorColor: const Color(0xFF01579B),
          autofillHints: const [AutofillHints.username, AutofillHints.email],
          decoration: _inputDecoration(hint: 'Work email', icon: Icons.mail_outline),
          onSubmitted: (_) => _login(),
        ),
        const SizedBox(height: 14),
        TextField(
          controller: password,
          style: _fieldText,
          cursorColor: const Color(0xFF01579B),
          obscureText: obscure,
          autofillHints: const [AutofillHints.password],
          decoration: _inputDecoration(
            hint: 'Password',
            icon: Icons.lock_outline,
            suffix: IconButton(
              icon: Icon(obscure ? Icons.visibility_outlined : Icons.visibility_off_outlined, size: 20),
              onPressed: () => setState(() => obscure = !obscure),
            ),
          ),
          onSubmitted: (_) => _login(),
        ),
        const SizedBox(height: 22),
        FilledButton(
          onPressed: loading ? null : _login,
          style: FilledButton.styleFrom(
            backgroundColor: const Color(0xFF01579B),
            minimumSize: const Size(double.infinity, 52),
            shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
            elevation: 0,
          ),
          child: loading
              ? const SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white))
              : Text('Continue', style: GoogleFonts.inter(fontWeight: FontWeight.w600, fontSize: 15)),
        ),
        const SizedBox(height: 20),
        Text(
          'Workers are invited by the CEO.\nA verification code is emailed before access.',
          textAlign: TextAlign.center,
          style: TextStyle(color: Colors.grey.shade500, fontSize: 12, height: 1.4),
        ),
      ],
    );
  }

  Widget _buildOtpForm() {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text('Email verification', style: GoogleFonts.inter(fontSize: 26, fontWeight: FontWeight.w700)),
        const SizedBox(height: 8),
        Text(
          'We sent a 6-digit code to $emailHint.\nIt expires in $expiresIn seconds.',
          style: TextStyle(color: Colors.grey.shade600, height: 1.4),
        ),
        const SizedBox(height: 28),
        if (error != null) _errorBox(error!),
        TextField(
          controller: otp,
          keyboardType: TextInputType.number,
          textAlign: TextAlign.center,
          style: GoogleFonts.jetBrainsMono(fontSize: 28, letterSpacing: 10, fontWeight: FontWeight.w600, color: const Color(0xFF111827)),
          cursorColor: const Color(0xFF01579B),
          maxLength: 6,
          inputFormatters: [FilteringTextInputFormatter.digitsOnly],
          decoration: _inputDecoration(hint: '••••••', icon: Icons.pin_outlined).copyWith(counterText: ''),
          onSubmitted: (_) => _verifyOtp(),
        ),
        const SizedBox(height: 22),
        FilledButton(
          onPressed: loading ? null : _verifyOtp,
          style: FilledButton.styleFrom(
            backgroundColor: const Color(0xFF01579B),
            minimumSize: const Size(double.infinity, 52),
            shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
            elevation: 0,
          ),
          child: loading
              ? const SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white))
              : Text('Verify & enter', style: GoogleFonts.inter(fontWeight: FontWeight.w600, fontSize: 15)),
        ),
        const SizedBox(height: 12),
        Row(
          mainAxisAlignment: MainAxisAlignment.spaceBetween,
          children: [
            TextButton(onPressed: loading ? null : _backToPassword, child: const Text('← Back')),
            TextButton(onPressed: loading ? null : _resendOtp, child: const Text('Resend code')),
          ],
        ),
      ],
    );
  }

  Widget _errorBox(String msg) {
    return Container(
      margin: const EdgeInsets.only(bottom: 16),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: const Color(0xFFFFEBEE),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: const Color(0xFFEF9A9A)),
      ),
      child: Text(msg, style: const TextStyle(color: Color(0xFFC62828), fontSize: 13)),
    );
  }

  Widget _feature(IconData icon, String text) {
    return Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: Row(children: [
        Icon(icon, color: Colors.white.withOpacity(0.9), size: 20),
        const SizedBox(width: 12),
        Text(text, style: TextStyle(color: Colors.white.withOpacity(0.9), fontSize: 14)),
      ]),
    );
  }

  /// Black text on white fields — visible in dark and light app themes.
  static const _fieldText = TextStyle(color: Color(0xFF111827), fontSize: 15, fontWeight: FontWeight.w500);
  static const _hintText = TextStyle(color: Color(0xFF9CA3AF), fontSize: 15);

  InputDecoration _inputDecoration({required String hint, required IconData icon, Widget? suffix}) {
    return InputDecoration(
      hintText: hint,
      hintStyle: _hintText,
      prefixIcon: Icon(icon, size: 20, color: const Color(0xFF6B7280)),
      suffixIcon: suffix,
      filled: true,
      fillColor: Colors.white,
      contentPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 16),
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(12),
        borderSide: BorderSide(color: Colors.grey.shade300),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(12),
        borderSide: BorderSide(color: Colors.grey.shade300),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(12),
        borderSide: const BorderSide(color: Color(0xFF01579B), width: 1.5),
      ),
    );
  }
}
