import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import '../../../core/providers/api_provider.dart';

class ReferralScreen extends ConsumerStatefulWidget {
  const ReferralScreen({super.key});

  @override
  ConsumerState<ReferralScreen> createState() => _ReferralScreenState();
}

class _ReferralScreenState extends ConsumerState<ReferralScreen> {
  Map<String, dynamic>? _data;
  String? _error;
  bool _loading = true;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final res = await ref.read(dioProvider).get('/user/referral');
      if (!mounted) return;
      final body = res.data;
      final map = body is Map && body['data'] is Map
          ? Map<String, dynamic>.from(body['data'] as Map)
          : Map<String, dynamic>.from(body as Map);
      setState(() => _data = map);
    } catch (_) {
      if (mounted) {
        setState(() => _error = 'Could not load your referral code. Sign in again and retry.');
      }
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final d = _data;
    final code = d?['code']?.toString() ?? '';
    final hasCode = d?['has_code'] == true && code.isNotEmpty;
    return Scaffold(
      appBar: AppBar(title: const Text('Invite a friend')),
      body: _loading
          ? const Center(child: CircularProgressIndicator())
          : ListView(
              padding: const EdgeInsets.all(20),
              children: [
                if (_error != null)
                  Text(_error!, style: TextStyle(color: Theme.of(context).colorScheme.error)),
                Text(
                  hasCode ? code : 'No code yet',
                  style: Theme.of(context).textTheme.headlineMedium,
                ),
                const SizedBox(height: 8),
                Text(
                  hasCode
                      ? 'Share this code. You earn ${d?['reward_percent'] ?? 10}% of the interest after your friend pays their loan in full.'
                      : (d?['message']?.toString() ?? 'Your code unlocks after your first loan is active.'),
                ),
                const SizedBox(height: 16),
                if (hasCode)
                  FilledButton.icon(
                    onPressed: () {
                      Clipboard.setData(ClipboardData(text: code));
                      ScaffoldMessenger.of(context).showSnackBar(
                        const SnackBar(content: Text('Code copied')),
                      );
                    },
                    icon: const Icon(Icons.copy),
                    label: const Text('Copy code'),
                  ),
                const SizedBox(height: 24),
                Text('Friends who used your code: ${d?['friends_referred'] ?? 0}'),
                Text('Rewards paid: KES ${d?['total_earned'] ?? 0}'),
              ],
            ),
    );
  }
}
