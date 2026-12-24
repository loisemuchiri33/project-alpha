import 'package:flutter/foundation.dart';

const int loanTermDays = 30;

class LoanPricing {
  static const double dailyInterestRate = 0.005;
  static const double facilityFeeKes = 150;

  static double quoteInterest(double amount) => amount * dailyInterestRate * loanTermDays;
  static double quoteFee(double amount) => amount >= 1000 ? facilityFeeKes : 0;
  static double quoteTotal(double amount) => amount + quoteInterest(amount) + quoteFee(amount);
}

enum LoanStatus { pending, active, completed, rejected, overdue }

@immutable
class Loan {
  final String id;
  final double principal;
  final double interest;
  final double fee;
  final double amountPaid;
  final int tenorDays;
  final LoanStatus status;
  final String purpose;
  final DateTime createdAt;
  final DateTime? dueDate;
  final DateTime? completedAt;

  const Loan({
    required this.id,
    required this.principal,
    required this.interest,
    required this.fee,
    required this.amountPaid,
    required this.tenorDays,
    required this.status,
    required this.purpose,
    required this.createdAt,
    this.dueDate,
    this.completedAt,
  });

  double get totalRepayment => principal + interest + fee;
  double get balance =>
      (totalRepayment - amountPaid).clamp(0.0, double.infinity).toDouble();
  bool get isOpen =>
      status == LoanStatus.active ||
      status == LoanStatus.pending ||
      status == LoanStatus.overdue;
  double get progress => totalRepayment <= 0
      ? 0.0
      : (amountPaid / totalRepayment).clamp(0.0, 1.0).toDouble();

  Loan copyWith({
    double? amountPaid,
    LoanStatus? status,
    DateTime? completedAt,
    DateTime? dueDate,
  }) {
    return Loan(
      id: id,
      principal: principal,
      interest: interest,
      fee: fee,
      amountPaid: amountPaid ?? this.amountPaid,
      tenorDays: tenorDays,
      status: status ?? this.status,
      purpose: purpose,
      createdAt: createdAt,
      dueDate: dueDate ?? this.dueDate,
      completedAt: completedAt ?? this.completedAt,
    );
  }
}

double availableLimitForLoans(double baseLimit, Iterable<Loan> loans) {
  var used = 0.0;
  var pending = 0.0;
  for (final loan in loans) {
    if (loan.status == LoanStatus.active || loan.status == LoanStatus.overdue) {
      used += loan.balance;
    } else if (loan.status == LoanStatus.pending) {
      pending += loan.principal;
    }
  }
  return (baseLimit - used - pending).clamp(0.0, double.infinity).toDouble();
}
