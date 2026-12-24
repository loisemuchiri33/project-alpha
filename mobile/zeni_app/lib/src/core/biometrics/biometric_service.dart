import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:local_auth/local_auth.dart';

class BiometricService {
  BiometricService({LocalAuthentication? auth, FlutterSecureStorage? storage})
      : _auth = auth ?? LocalAuthentication(),
        _storage = storage ?? const FlutterSecureStorage();

  final LocalAuthentication _auth;
  final FlutterSecureStorage _storage;

  static const _enabledKey = 'bio_unlock_enabled';
  static const _phoneKey = 'bio_phone';

  Future<bool> deviceSupportsBiometrics() async {
    try {
      final canCheckBiometrics = await _auth.canCheckBiometrics;
      final deviceSupported = await _auth.isDeviceSupported();
      return canCheckBiometrics && deviceSupported;
    } on PlatformException {
      return false;
    }
  }

  Future<List<BiometricType>> availableTypes() async {
    try {
      return await _auth.getAvailableBiometrics();
    } on PlatformException {
      return [];
    }
  }

  Future<bool> isEnabled() async =>
      await _storage.read(key: _enabledKey) == 'true';

  Future<void> enableForPhone(String phone) async {
    await _storage.write(key: _enabledKey, value: 'true');
    await _storage.write(key: _phoneKey, value: phone);
  }

  Future<void> disable() async {
    await _storage.write(key: _enabledKey, value: 'false');
    await _storage.delete(key: _phoneKey);
  }

  Future<String?> savedPhone() => _storage.read(key: _phoneKey);

  Future<bool> authenticate({String reason = 'Unlock Zeni'}) async {
    try {
      if (!await deviceSupportsBiometrics()) return false;
      return await _auth.authenticate(
        localizedReason: reason,
        options: const AuthenticationOptions(
          biometricOnly: false,
          stickyAuth: true,
          useErrorDialogs: true,
        ),
      );
    } on PlatformException {
      return false;
    }
  }
}
