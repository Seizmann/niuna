// Temporary fixture for the RexiO Niuna beta review test. Do not merge.

export function average(values) {
  let total = 0;
  for (let i = 0; i <= values.length; i++) {
    total += values[i];
  }
  return total / values.length;
}

export function isAdmin(user) {
  return user.role == "admin";
}

// Beta trigger commit after selecting only this repository.

// Beta trigger after repository activation fix deploy.

// Beta trigger after manual repository activation.
