"""在临时目录应用实验补丁，使用 Go overlay 对照编译，不覆盖工作区源码。"""
import json
import shutil
import subprocess
import tempfile
from pathlib import Path

source = Path("internal/repo/persistent/checkout/checkout.go")
patch = Path("deployments/monitor/experiment/batch.patch").resolve()
out = Path("bin")
out.mkdir(exist_ok=True)
samples = []

with tempfile.TemporaryDirectory() as temp:
    folder = Path(temp)
    copy = folder / source
    copy.parent.mkdir(parents=True)
    shutil.copyfile(source, copy)
    subprocess.run(["git", "apply", "--unidiff-zero", str(patch)], cwd=temp, check=True)
    overlay = folder / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(source.resolve()): str(copy)}}))
    for name, options in [("before", []), ("after", ["-overlay", str(overlay)])]:
        subprocess.run(["go", "test", "-c", *options, "-o", str(folder / name), "./integration-test"], check=True)
    for trial in (1, 2, 3):
        # 每轮交换执行顺序，降低总是先跑同一版本带来的影响。
        order = ["before", "after"] if trial % 2 else ["after", "before"]
        for variant in order:
            print(f"第 {trial} 轮 {variant}", flush=True)
            subprocess.run([str(folder / variant), "-test.run", "^TestSustainedCheckout$", "-test.v"],
                           cwd="integration-test", check=True)
            samples.append(dict(variant=variant, trial=trial,
                                stages=json.loads((out / "soak.json").read_text())))

(out / "comparison.json").write_text(json.dumps(samples, indent=2) + "\n")
