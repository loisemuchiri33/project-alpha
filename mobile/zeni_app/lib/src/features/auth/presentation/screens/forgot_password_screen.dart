import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import '../../../../core/providers/api_provider.dart';

class ForgotPasswordScreen extends ConsumerStatefulWidget {
  const ForgotPasswordScreen({super.key});

  @override
  ConsumerState<ForgotPasswordScreen> createState() => _ForgotPasswordScreenState();
}

class _ForgotPasswordScreenState extends ConsumerState<ForgotPasswordScreen> {
  final _phone = TextEditingController();
  final _email = TextEditingController();
  final _token = TextEditingController();
  final _password = TextEditingController();
  final _confirm = TextEditingController();
  int _step = 0;
  bool _busy = false;
  String? _message;
  String? _error;

  @override
  void dispose() {
    _phone.dispose();
    _email.dispose();
    _token.dispose();
    _password.dispose();
    _confirm.dispose();
    super.dispose();
  }

  Future<void> _requestCode() async {
    setState(() {
      _busy = true;
      _error = null;
      _message = null;
    });
    try {
      await ref.read(dioProvider).post('/auth/forgot-password', data: {
        if (_phone.text.trim().isNotEmpty) 'phone': _phone.text.trim(),
        if (_email.text.trim().isNotEmpty) 'email': _email.text.trim(),
        'channel': 'email',
      });
      if (!mounted) return;
      setState(() {
        _step = 1;
        _message = 'If an account exists, a reset code was sent. Enter it below.';
      });
    } catch (_) {
      if (mounted) setState(() => _error = 'Could not request reset. Try again.');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _reset() async {
    final password = _password.text;
    final hasLetter = RegExp(r'[A-Za-z]').hasMatch(password);
    final hasDigit = RegExp(r'[0-9]').hasMatch(password);
    final hasSymbol = password.codeUnits.any((code) =>
        code >= 33 &&
        code <= 126 &&
        !(code >= 48 && code <= 57) &&
        !(code >= 65 && code <= 90) &&
        !(code >= 97 && code <= 122));
    if (password.length < 10 || password.length > 128 || !hasLetter || !hasDigit || !hasSymbol) {
      setState(() => _error = 'Use 10–128 characters with a letter, number, and symbol.');
      return;
    }
    if (_password.text != _confirm.text) {
      setState(() => _error = 'Passwords do not match.');
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref.read(dioProvider).post('/auth/reset-password', data: {
        'token': _token.text.trim(),
        'new_password': _password.text,
      });
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Password updated. Sign in with the new password.')),
      );
      context.go('/login');
    } catch (_) {
      if (mounted) setState(() => _error = 'Invalid or expired code. Request a new one.');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final cs = Theme.of(context).colorScheme;
    return Scaffold(
      appBar: AppBar(
        title: const Text('Forgot password'),
        leading: IconButton(icon: const Icon(Icons.arrow_back), onPressed: () => context.pop()),
      ),
      body: ListView(
        padding: const EdgeInsets.all(24),
        children: [
          Text(
            _step == 0 ? 'Reset access' : 'Choose a new password',
            style: Theme.of(context).textTheme.headlineSmall?.copyWith(fontWeight: FontWeight.w800),
          ),
          const SizedBox(height: 8),
          Text(
            _step == 0
                ? 'Enter the phone or email on your Zeni account. We will email a reset code if it matches.'
                : 'Paste the code from your email, then set a new password.',
            style: TextStyle(color: cs.onSurface.withValues(alpha: 0.65)),
          ),
          const SizedBox(height: 24),
          if (_step == 0) ...[
            TextField(
              controller: _phone,
              keyboardType: TextInputType.phone,
              style: TextStyle(color: cs.onSurface),
              decoration: const InputDecoration(labelText: 'Phone (optional)', prefixIcon: Icon(Icons.phone_outlined)),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: _email,
              keyboardType: TextInputType.emailAddress,
              style: TextStyle(color: cs.onSurface),
              decoration: const InputDecoration(labelText: 'Account email (optional)', prefixIcon: Icon(Icons.email_outlined)),
            ),
            const SizedBox(height: 20),
            FilledButton(
              onPressed: _busy ? null : _requestCode,
              style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(50)),
              child: _busy
                  ? const SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2))
                  : const Text('Send reset code'),
            ),
          ] else ...[
            TextField(
              controller: _token,
              style: TextStyle(color: cs.onSurface),
              decoration: const InputDecoration(labelText: 'Reset code', prefixIcon: Icon(Icons.pin_outlined)),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: _password,
              obscureText: true,
              style: TextStyle(color: cs.onSurface),
              decoration: const InputDecoration(labelText: 'New password', prefixIcon: Icon(Icons.lock_outline)),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: _confirm,
              obscureText: true,
              style: TextStyle(color: cs.onSurface),
              decoration: const InputDecoration(labelText: 'Confirm password', prefixIcon: Icon(Icons.lock_outline)),
            ),
            const SizedBox(height: 20),
            FilledButton(
              onPressed: _busy ? null : _reset,
              style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(50)),
              child: _busy
                  ? const SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2))
                  : const Text('Update password'),
            ),
            TextButton(onPressed: () => setState(() => _step = 0), child: const Text('Request a new code')),
          ],
          if (_message != null) ...[
            const SizedBox(height: 12),
            Text(_message!, style: TextStyle(color: cs.primary, fontWeight: FontWeight.w600)),
          ],
          if (_error != null) ...[
            const SizedBox(height: 12),
            Text(_error!, style: TextStyle(color: cs.error, fontWeight: FontWeight.w600)),
          ],
        ],
      ),
    );
  }
}
