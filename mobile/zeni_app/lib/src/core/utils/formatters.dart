import 'package:intl/intl.dart';

final kes = NumberFormat.currency(locale: 'en', symbol: 'KES ', decimalDigits: 0);
final kesExact = NumberFormat.currency(locale: 'en', symbol: 'KES ', decimalDigits: 2);
final dayFmt = DateFormat('d MMM yyyy');
final timeAgoFmt = DateFormat('d MMM · HH:mm');
