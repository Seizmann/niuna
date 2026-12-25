// Temporary fixture for RexiO Niuna autonomy auto-fix live test.
// This file intentionally contains bugs. Do not merge.

function average(values) {
  let total = 0;
  for (let i = 0; i < values.length; i++) {
    total += values[i];
  }
  return total / values.length;
}

function getDisplayName(user) {
  if (user == null || user.profile == null || user.profile.name == null) {
    return "";
  }
  return user.profile.name.toUpperCase();
}

module.exports = { average, getDisplayName };
