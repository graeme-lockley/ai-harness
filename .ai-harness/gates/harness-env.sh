# Sourced by gates that run this repo's tests. The gate itself runs under the harness, so its
# HARNESS_* / PROJECT_HOME / SYSTEM_HOME would leak into tests that start child processes.
for v in $(env | sed -n 's/^\(HARNESS_[A-Za-z0-9_]*\)=.*/\1/p'); do
  unset "$v"
done
unset PROJECT_HOME SYSTEM_HOME
