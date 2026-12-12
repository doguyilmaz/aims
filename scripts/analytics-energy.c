// macOS only. Sample the isolated CLI before reaping it. ri_energy_nj is
// a process energy estimate, not a measurement of whole-device discharge.
#include <libproc.h>
#include <stdio.h>
#include <sys/resource.h>
#include <sys/wait.h>
#include <unistd.h>

int main(int argc, char **argv) {
    if (argc < 2) return 2;
    pid_t pid = fork();
    if (pid < 0) return 2;
    if (!pid) {
        execv(argv[1], &argv[1]);
        _exit(127);
    }
    siginfo_t status = {0};
    if (waitid(P_PID, pid, &status, WEXITED | WNOWAIT)) return 2;
    struct rusage_info_v6 info = {0};
    if (proc_pid_rusage(pid, RUSAGE_INFO_V6, (rusage_info_t *)&info))
        perror("proc_pid_rusage");
    struct rusage usage = {0};
    int code;
    if (wait4(pid, &code, 0, &usage) < 0 || !WIFEXITED(code) || WEXITSTATUS(code)) return 1;
    double cpu = (usage.ru_utime.tv_sec + usage.ru_stime.tv_sec) * 1000.0 +
                 (usage.ru_utime.tv_usec + usage.ru_stime.tv_usec) / 1000.0;
    fprintf(stderr, "%.3f %ld %llu %llu\n", cpu, usage.ru_maxrss,
            info.ri_logical_writes, info.ri_energy_nj);
    return 0;
}
