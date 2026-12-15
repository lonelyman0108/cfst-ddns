// 执行结果与 DNS 变更的固定说明（对应后端 messageKey）
export default {
  run: {
    canceled: "キャンセル済み",
    dryRunDone: "ドライラン完了（DNS は変更していません）",
    dnsUpdated: "DNS レコードを更新しました",
    ipUnchanged: "IP に変更はありません",
    partialFailed: "{total} 件中 {failed} 件のレコード更新に失敗しました",
    allFailed: "すべての DNS レコードの更新に失敗しました",
    noIP: "利用可能な IP を取得できなかったため、DNS レコードは変更していません",
    healthNoQualifiedIP: "ヘルスチェックのしきい値を満たす新しい IP が見つからなかったため、DNS レコードは変更されませんでした",
    verifyFailed: "プロトコル検証を通過した候補 IP がなかったため、DNS レコードは変更されませんでした",
    noTargets: "タスクに対象レコードが設定されていません",
    proxyDetected: "テスト通信がプロキシを経由しているため、DNS レコードは変更していません",
    healthSnapshot: "ヘルスチェック起点の実行中に DNS 対象が変化したか安全に更新できなくなったため、レコードは変更していません",
  },
  change: {
    keptNoIP: "利用可能な IP がないため、既存のレコードを保持しました",
    healthTargetChanged: "ヘルスチェック対象が変化またはスキップされたため、既存のレコードを保持しました",
  },
}
