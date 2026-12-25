// Temporary fixture for RexiO Niuna autonomy auto-fix live test.
// This file intentionally contains bugs. Do not merge.

function average(values) {
  let total = 0;
  // Bug: off-by-one — i <= values.length reads past the end,
  // adding undefined and making the result NaN.
  for (let i = 0; i <= values.length; i++) {
    total += values[i];
  }
  return total / values.length;
}

function getDisplayName(user) {
  // Bug: crashes when user is null or undefined.
  return user.profile.name.toUpperCase();
}

module.exports = { average, getDisplayName };
