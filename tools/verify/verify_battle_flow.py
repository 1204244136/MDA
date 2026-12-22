"""用合成画面和虚拟控制器验证推图和共享战斗分派、点击取框与退出路径。"""

import argparse
import ctypes as C
from io import BytesIO
import json
from pathlib import Path
import tempfile
import time
from typing import NamedTuple

from PIL import Image

from verify_scene_navigation import (
    B, FAILED, I, P, ROOT, SIZE, SUCCEEDED, ControllerCallbacks, load_api, read_jsonc, reco_type,
)


class Step(NamedTuple):
    target: str
    visible: tuple[str, ...]
    previous_frames: int = 0


def click(target, *visible):
    """首项是应该被点到的识别框，其余项也同时可见。"""
    return Step(target, (target, *visible))


def delayed(step, frames=1):
    """切换前保留上次的画面，模拟点击已受理但按钮尚未消失。"""
    return step._replace(previous_frames=frames)


def cases():
    normal = click("BattleMainVisible", "BattleAvailable")
    quick = click("QuickBattleVisible", "QuickBattleAvailable", "BattleMainVisible", "BattleAvailable")
    confirm = click("CommonConfirmAction", "BattleMainVisible", "BattleAvailable")
    payment = click("CommonCancelOptionVisible", "CommonGemCostNoticeVisible", "CommonConfirmAction",
                    "BattleMainVisible", "BattleAvailable", "QuickBattleVisible", "QuickBattleAvailable")
    desktop = click("BattleEnableAutoAim", "BattleDesktopCombatHudVisible")
    mobile = click("BattleEnableAutoCombat", "BattleMobileCombatHudVisible")
    win = click("BattleSettlementContinueVisible")
    lose = click("CommonGoBack", "BattleFailedVisible")
    start = click("MultipleBattleClickStartBattle", "MultipleBattleClickMaxVisible")
    maximum = click("MultipleBattleClickMaxVisible", "MultipleBattleClickMaxAvailable",
                    "MultipleBattleDialogFlow", "MultipleBattleClickStartBattle")
    next_stage = click("BattleNextStateVisible", "BattleNextStateAvailable", "BattleSettlementContinueVisible")
    monster = click("MapPushingMonsterTarget", "MapPushingMinimapVisible", "MapPushingPageEntered")
    plate = click("MapPushingFullMapPlateTarget", "MapPushingMinimapVisible", "MapPushingPageEntered")
    story = click("CommonSkipPlot")
    return {
        "普通战斗进入桌面 HUD 后胜利": [normal, desktop, win],
        "普通战斗进入手机 HUD 后战败": [normal, mobile, lose],
        "首次点击无效后重试": [normal, normal, win],
        "准备页已有出击确认时直接确认": [confirm, win],
        "出击按钮不可用时不代点确认": [click("BattleClosePage", "BattleMainVisible", "CommonConfirmAction")],
        "出击确认优先于底层的再次出击": [normal, confirm, win],
        "出击确认后仍在准备页时重试": [normal, confirm, normal, win],
        "出击前已有扣费遮罩，只取消": [payment],
        "出击后出现扣费遮罩，只取消一次": [normal, payment],
        "快速战斗优先于普通战斗": [quick, win],
        "快速战斗按钮滞留后自动结算": [quick, delayed(win, 4)],
        "快速战斗按钮滞留后弹出次数选择": [quick, delayed(maximum), start, win],
        "快速战斗后取消迟到的消费确认": [quick, delayed(payment)],
        "进行战斗按钮滞留后自动结算": [quick, start, delayed(win, 4)],
        "进行战斗后取消迟到的消费确认": [quick, start, delayed(payment)],
        "快速战斗无响应时超时且不补点": [quick],
        "进行战斗无响应时超时且不补点": [quick, start],
        "连续两场快速战斗各提交一次": [monster, quick, start, win, monster, quick, start, win],
        "快速战斗不可用时走普通战斗": [click("BattleMainVisible", "BattleAvailable", "QuickBattleVisible"), win],
        "均不可用时关闭战斗页": [click("BattleClosePage", "BattleMainVisible", "QuickBattleVisible")],
        "多次战斗点 MAX 后开始": [quick, maximum, start, win],
        "多次战斗 MAX 不可用时直接开始": [
            quick, click("MultipleBattleClickStartBattle", "MultipleBattleDialogFlow", "MultipleBattleClickMaxVisible"), win,
        ],
        "下一关优先于结算": [normal, desktop, next_stage, win],
        "下一关不可用时结算": [normal, desktop, click("BattleSettlementContinueVisible", "BattleNextStateVisible")],
        "胜利优先于自动战斗和通用确认": [
            normal, click("BattleSettlementContinueVisible", "BattleEnableAutoCombat", "CommonConfirmAction"),
        ],
        "战败优先于通用确认": [normal, click("CommonGoBack", "BattleFailedVisible", "CommonConfirmAction")],
        "跳过首领过场并确认": [normal, click("BattleBossCutsceneVisible"), click("CommonConfirmAction"), win],
        "剧情入口转入战斗": [normal, click("DialoguesSkipStory", "DialoguesMainVisible"), win],
        "直接进入战败结算": [normal, lose],
        "连续结算直到提示消失": [normal, win, win, win],
        "点怪后直接出击并回到野外": [monster, normal, win],
        "机关触发战斗并回到野外": [plate, normal, win],
        "点怪后跳剧情再选怪": [monster, story, monster, normal, win],
        "移动结束后重选并优先处理机关": [
            monster, monster, click("MapPushingFullMapPlateTarget", "MapPushingMonsterTarget",
                                    "MapPushingMinimapVisible"), story,
        ],
        "连续两场战斗均返回野外": [monster, normal, win, monster, normal, win],
    }


def make_probe():
    # 每个基础识别对应一个独立色块。只替换基础识别并压缩等待，组合、优先级、点击和回栈均由原节点执行。
    pipeline = ROOT / "assets/resource/pipeline"
    nodes = read_jsonc(pipeline / "Battle/Battle.json")
    for path in ("Common/Interaction.json", "Common/Dialogues.json", "MapPushing/MapPushing.json"):
        nodes.update(read_jsonc(pipeline / path))
    overrides, boxes = {}, {}
    for name, node in nodes.items():
        override = {"timeout": 400, "rate_limit": 5, "pre_delay": 0, "post_delay": 0,
                    "pre_wait_freezes": 0, "post_wait_freezes": 0}
        if reco_type(node) not in {"And", "Or", "DirectHit"}:
            x, y = 20 + len(boxes) % 40 * 30, 20 + len(boxes) // 40 * 30
            boxes[name] = (x, y, x + 16, y + 16)
            override["recognition"] = {"type": "ColorMatch", "param": {
                "roi": [x, y, 16, 16], "roi_offset": [0, 0, 0, 0], "method": 4,
                "lower": [250] * 3, "upper": [255] * 3, "count": 100,
            }}
        overrides[name] = override
    overrides["__BattleProbe"] = {"next": ["BattleEntryFlow"], "timeout": 400, "pre_delay": 0, "post_delay": 0}
    # 仅野外父循环能到达该终点，验证子流程没有跳错层或提前结束。
    overrides["MapPushingTaskFlow"]["next"] = [*nodes["MapPushingTaskFlow"]["next"], "__MapReturned"]
    overrides["__MapReturned"] = {"pre_delay": 0, "post_delay": 0}
    return json.dumps(overrides).encode(), boxes


def frame(boxes, visible):
    image = Image.new("RGB", (1280, 720))
    for name in visible:
        image.paste("white", boxes[name])
    data = BytesIO()
    image.save(data, format="PNG")
    return data.getvalue()


def verify(maa, resource):
    overrides, boxes = make_probe()
    callbacks, refs = ControllerCallbacks(), []
    screens, clicks, completed = [], [], []

    def bind(name, result, args, fn):
        cb = C.CFUNCTYPE(result, *args)(fn)
        refs.append(cb)
        setattr(callbacks, name, C.cast(cb, P).value)

    def capture(_, buffer):
        index = min(len(clicks), len(screens) - 1)
        if remaining[index]:
            remaining[index] -= 1
            index -= 1
        data = screens[index]
        return maa.MaaImageBufferSetEncoded(buffer, data, len(data))

    def record_click(x, y, _):
        hit = next((name for name, (left, top, right, bottom) in boxes.items()
                    if left <= x < right and top <= y < bottom), (x, y))
        clicks.append(hit)
        return 1

    def on_event(_, message, details, __):
        if message == b"Node.PipelineNode.Succeeded":
            completed.append(json.loads(details)["node_details"]["name"])

    sink = C.CFUNCTYPE(None, P, C.c_char_p, C.c_char_p, P)(on_event)

    bind("connect", B, [P], lambda _: 1)
    bind("connected", B, [P], lambda _: 1)
    bind("request_uuid", B, [P, P], lambda _, buf: maa.MaaStringBufferSet(buf, b"battle-fixture"))
    bind("get_features", SIZE, [P], lambda _: 0)
    bind("screencap", B, [P, P], capture)
    bind("click", B, [I, I, P], record_click)
    bind("inactive", B, [P], lambda _: 1)
    controller = maa.MaaCustomControllerCreate(C.byref(callbacks), None)
    tasker = maa.MaaTaskerCreate()
    try:
        assert maa.MaaControllerWait(controller, maa.MaaControllerPostConnection(controller)) == SUCCEEDED
        assert maa.MaaTaskerBindResource(tasker, resource)
        assert maa.MaaTaskerBindController(tasker, controller)
        maa.MaaTaskerAddContextSink(tasker, C.cast(sink, P), None)
        scenarios = cases()
        for label, steps in scenarios.items():
            clicks.clear()
            completed.clear()
            expected = [step.target for step in steps]
            remaining = [step.previous_frames for step in steps] + [0]
            # 用例停在提交动作时，保持按钮可见直到识别超时。
            stuck = expected[-1] in {"QuickBattleVisible", "MultipleBattleClickStartBattle"}
            # 取消后原出击页仍然可见，错误的 JumpBack 会在这里再次点击。
            after = ("BattleMainVisible", "BattleAvailable") if expected[-1] == "CommonCancelOptionVisible" else ()
            if stuck:
                after = steps[-1].visible
            screens[:] = [frame(boxes, step.visible) for step in steps] + [frame(boxes, after)]
            field = "MapPushingPageEntered" in steps[0].visible
            entry = b"MapPushingTaskFlow" if field else b"__BattleProbe"
            job = maa.MaaTaskerPostTask(tasker, entry, overrides)
            deadline = time.monotonic() + 5
            while maa.MaaTaskerStatus(tasker, job) in (1000, 2000):
                if time.monotonic() > deadline:
                    maa.MaaTaskerWait(tasker, maa.MaaTaskerPostStop(tasker))
                    raise AssertionError((label, "超时", clicks))
                time.sleep(0.005)
            status = maa.MaaTaskerWait(tasker, job)
            assert status == (FAILED if stuck else SUCCEEDED) and clicks == expected, (label, status, clicks, expected)
            # 只检查首击路径，确认弹窗与点击失效后的重试可以穿插其他节点。
            for index, name in enumerate(completed):
                if name == "BattleEntryFlow":
                    assert completed[index - 1] in {
                        "__BattleProbe", "MapPushingClickMonster", "MapPushingClickPlate",
                    }, (label, completed)
                    assert completed[index + 1] in {
                        "BattleEnterNormalBattle", "BattleEnterQuickBattle", "BattleConfirmNormalBattle",
                        "CommonPurchaseGemBlocked", "BattleClosePage",
                    }, (label, completed)
            if field:
                waits = sum(
                    target.startswith("MapPushing") and "MapPushingMinimapVisible" in step.visible
                    for target, step in zip(expected, steps[1:])
                )
                assert completed[-1] == "__MapReturned", (label, completed)
                assert completed.count("MapPushingWaitForTravel") == waits, (label, completed)
            print(f"[PASS] {label}")
        print(f"{len(scenarios)} 组战斗流程通过，所有点击均由虚拟控制器接收。")
    finally:
        maa.MaaTaskerDestroy(tasker)
        maa.MaaControllerDestroy(controller)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dll", type=Path, default=ROOT / "deps/bin/MaaFramework.dll")
    args = parser.parse_args()
    logs = Path(tempfile.mkdtemp(prefix="mda-battle-"))
    maa, cookie = load_api(args.dll.resolve(), logs)
    print(f"MaaFramework {maa.MaaVersion().decode()}，日志目录 {logs}")
    resource = maa.MaaResourceCreate()
    try:
        job = maa.MaaResourcePostBundle(resource, str(ROOT / "assets/resource").encode())
        assert maa.MaaResourceWait(resource, job) == SUCCEEDED, "资源加载失败"
        verify(maa, resource)
    finally:
        maa.MaaResourceDestroy(resource)
        cookie.close()


if __name__ == "__main__":
    main()
