"use client";

import React from "react";
import { Button, Col, Empty, Flex, Form, Input, Row, Select, Space, Switch, Tag } from "antd";
import { DeleteOutlined, ImportOutlined, LinkOutlined, PlusOutlined } from "@ant-design/icons";
import styles from "./index.module.less";

interface DirectSitesSectionProps {
  count: number;
  onOpenImport?: () => void;
}

export default function DirectSitesSection({ count, onOpenImport }: DirectSitesSectionProps) {
  return (
    <div className={styles.sectionBlock}>
      <Form.List name="customDirectSites">
        {(fields, { add, remove }) => (
          <>
            <div className={styles.sectionHeader}>
              <div className={styles.sectionTitle}>
                <LinkOutlined style={{ color: "#eb2f96" }} />
                <span>自定义直连源</span>
                <Tag color={count > 0 ? "magenta" : "default"}>共 {count} 项</Tag>
              </div>
              <Space size={8} wrap>
                {onOpenImport ? (
                  <Button
                    size="small"
                    icon={<ImportOutlined />}
                    onClick={onOpenImport}
                  >
                    导入 JSON
                  </Button>
                ) : null}
                <Button
                  size="small"
                  type="dashed"
                  icon={<PlusOutlined />}
                  onClick={() =>
                    add({
                      key: "",
                      name: "",
                      type: 1,
                      api: "",
                      searchable: true,
                      enabled: true,
                    })
                  }
                >
                  添加直连源
                </Button>
              </Space>
            </div>

            {fields.length === 0 ? (
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无自定义直连源" />
            ) : (
              <Flex vertical gap={12}>
                {fields.map(({ key, name, ...restField }) => (
                  <div key={key} className={styles.directSiteItem}>
                    <Form.Item {...restField} name={[name, "key"]} hidden>
                      <Input />
                    </Form.Item>
                    <Row gutter={[12, 8]} align="middle">
                      <Col xs={24} sm={8} md={5}>
                        <Form.Item
                          {...restField}
                          name={[name, "name"]}
                          label="站点名称"
                          rules={[{ required: true, message: "请输入站点名称" }]}
                          style={{ marginBottom: 0 }}
                        >
                          <Input placeholder="站点显示名称" maxLength={64} />
                        </Form.Item>
                      </Col>
                      <Col xs={12} sm={6} md={4}>
                        <Form.Item
                          {...restField}
                          name={[name, "type"]}
                          label="源类型"
                          style={{ marginBottom: 0 }}
                        >
                          <Select
                            options={[
                              { label: "JSON", value: 1 },
                              { label: "XML", value: 0 },
                            ]}
                          />
                        </Form.Item>
                      </Col>
                      <Col xs={24} sm={10} md={9}>
                        <Form.Item
                          {...restField}
                          name={[name, "api"]}
                          label="接口地址"
                          rules={[{ required: true, message: "请输入接口地址" }]}
                          style={{ marginBottom: 0 }}
                        >
                          <Input
                            placeholder="https://example.com/api.php/provide/vod"
                            maxLength={512}
                          />
                        </Form.Item>
                      </Col>
                      <Col xs={8} sm={6} md={2}>
                        <Form.Item
                          {...restField}
                          name={[name, "searchable"]}
                          label="参与搜索"
                          valuePropName="checked"
                          style={{ marginBottom: 0 }}
                        >
                          <Switch size="small" />
                        </Form.Item>
                      </Col>
                      <Col xs={8} sm={6} md={2}>
                        <Form.Item
                          {...restField}
                          name={[name, "enabled"]}
                          label="启用"
                          valuePropName="checked"
                          style={{ marginBottom: 0 }}
                        >
                          <Switch size="small" />
                        </Form.Item>
                      </Col>
                      <Col xs={8} sm={6} md={2}>
                        <Form.Item label=" " style={{ marginBottom: 0 }}>
                          <Button
                            danger
                            type="text"
                            icon={<DeleteOutlined />}
                            onClick={() => remove(name)}
                          >
                            删除
                          </Button>
                        </Form.Item>
                      </Col>
                    </Row>
                  </div>
                ))}
              </Flex>
            )}
          </>
        )}
      </Form.List>
    </div>
  );
}
