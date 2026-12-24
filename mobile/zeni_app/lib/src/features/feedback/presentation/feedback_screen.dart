import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

class FeedbackScreen extends StatefulWidget {
  const FeedbackScreen({super.key});

  @override
  State<FeedbackScreen> createState() => _FeedbackScreenState();
}

class _FeedbackScreenState extends State<FeedbackScreen> {
  final _what = TextEditingController();
  final _where = TextEditingController();
  bool _busy = false;

  @override
  void dispose() {
    _what.dispose();
    _where.dispose();
    super.dispose();
  }

  Future<void> _send() async {
    final note = _what.text.trim();
    if (note.length < 8) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Write what you tried and what went wrong.')),
      );
      return;
    }
    setState(() => _busy = true);
    final body = Uri.encodeComponent(
      'What I did:\n$note\n\nWhere in the app:\n${_where.text.trim()}\n',
    );
    final uri = Uri.parse(
      'mailto:mburu3956@gmail.com?subject=${Uri.encodeComponent('Zeni tester feedback')}&body=$body',
    );
    final ok = await launchUrl(uri);
    if (mounted) {
      setState(() => _busy = false);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(ok ? 'Opening your email app…' : 'Could not open email. Write to mburu3956@gmail.com'),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Send feedback')),
      body: ListView(
        padding: const EdgeInsets.all(20),
        children: [
          const Text('Use your real account. Tell us the exact screen and what you expected. That is the feedback we can fix.'),
          const SizedBox(height: 16),
          TextField(
            controller: _where,
            decoration: const InputDecoration(labelText: 'Screen', hintText: 'Login, KYC, loan, referral…'),
          ),
          const SizedBox(height: 12),
          TextField(
            controller: _what,
            minLines: 5,
            maxLines: 8,
            decoration: const InputDecoration(labelText: 'What happened', hintText: 'I tapped Pay, then…'),
          ),
          const SizedBox(height: 16),
          FilledButton(
            onPressed: _busy ? null : _send,
            child: Text(_busy ? 'Sending…' : 'Email this feedback'),
          ),
        ],
      ),
    );
  }
}
